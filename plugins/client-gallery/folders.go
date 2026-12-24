package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

// Folder limits: media.list is asked for pages of 100 (the most core honours)
// and a folder holds at most 10000 files. The cover picker lists the first 200.
const (
	folderPage     = 100
	folderMaxFiles = 10000
	pickerFiles    = 200
)

// folderUse names the gallery that already holds a folder.
type folderUse struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// folderInfo is what the set picker needs about one media folder.
type folderInfo struct {
	Name    string     `json:"name"`
	Count   int        `json:"count"`
	Private bool       `json:"private"`
	UsedBy  *folderUse `json:"used_by,omitempty"`
}

// mediaItem is one file of media.list; only what the checks and the cover picker use.
type mediaItem struct {
	ID        string          `json:"id"`
	Filename  string          `json:"filename"`
	MimeType  string          `json:"mime_type"`
	PublicURL *string         `json:"public_url"`
	Access    json.RawMessage `json:"access"`
}

// folderName is the core folder rule (PLUGIN_API media.list).
var folderName = regexp.MustCompile(`^/?[A-Za-z0-9 _-]{1,60}$`)

// folderKey is the case-insensitive identity of a folder: no leading slash, lower case.
func folderKey(name string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "/"))
}

// setKey turns a folder name into a slug of [a-z0-9-], 1 to 61 characters:
// lower case, spaces and underscores become hyphens, runs collapse, ends are trimmed.
func setKey(name string) string {
	var b strings.Builder
	for _, c := range folderKey(name) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		default:
			b.WriteByte('-')
		}
	}
	s := strings.Join(strings.FieldsFunc(b.String(), func(c rune) bool { return c == '-' }), "-")
	if len(s) > 61 {
		s = strings.Trim(s[:61], "-")
	}
	if s == "" {
		return "set"
	}
	return s
}

// sqlFolderUsedBy finds the gallery that holds a folder. $1 folder_key.
// It always returns one row: the gallery as {id,title}, or null.
const sqlFolderUsedBy = `SELECT COALESCE((SELECT jsonb_build_object('id', g.id, 'title', g.title)
  FROM cg_sets s JOIN cg_galleries g ON g.id = s.gallery_id WHERE s.folder_key = $1 LIMIT 1), 'null'::jsonb)`

// checkFolder pages media.list for the folder until total files are read or a
// page comes back empty. The offset advances by the items returned, not by
// the limit asked, so a host that clamps pages still yields every file once.
// and reports whether it is private: files, none public, none gated. It
// returns the files (ids and names) for the cover picker. A name that breaks
// the folder rule makes no host call and comes back with Count 0.
func checkFolder(name string) (folderInfo, []mediaItem, error) {
	info := folderInfo{Name: strings.TrimSpace(name)}
	if !folderName.MatchString(info.Name) {
		return info, nil, nil
	}
	var items []mediaItem
	total := 0
	for len(items) < folderMaxFiles {
		var res struct {
			Items []mediaItem `json:"items"`
			Total int         `json:"total"`
		}
		args := map[string]any{"folder": info.Name, "limit": folderPage, "offset": len(items)}
		if err := callHost(sdk.FnMediaList, args, &res); err != nil {
			return info, nil, err
		}
		total = res.Total
		items = append(items, res.Items...)
		if len(items) >= total || len(res.Items) == 0 {
			break
		}
	}
	info.Count = total
	info.Private = total > 0
	for _, it := range items {
		if it.PublicURL != nil || (len(it.Access) > 0 && string(it.Access) != "null") {
			info.Private = false
			break
		}
	}
	if err := dbJSON(sqlFolderUsedBy, &info.UsedBy, folderKey(info.Name)); err != nil {
		return info, nil, err
	}
	return info, items, nil
}

// folderRefusal returns the owner-facing message, or "" when the folder can be a set.
func folderRefusal(f folderInfo) string {
	switch {
	case !folderName.MatchString(f.Name):
		return "Folder names are 1 to 60 letters, digits, spaces, hyphens or underscores."
	case f.Count > folderMaxFiles:
		return fmt.Sprintf("The folder \"%s\" has more than %d files.", f.Name, folderMaxFiles)
	case f.Count == 0:
		return fmt.Sprintf("No private files found in the folder \"%s\". Check the name in Media, or grant Private media on the Permissions tab.", f.Name)
	case !f.Private:
		return fmt.Sprintf("The folder \"%s\" is public. Only private folders can be gallery sets: make it private in Media first.", f.Name)
	}
	return ""
}

// sqlFolderList lists the folders in use, newest set order by title then
// position, at most 500. No arguments.
const sqlFolderList = `SELECT COALESCE(jsonb_agg(jsonb_build_object('name', x.folder, 'count', x.file_count,
  'gallery_id', x.gid, 'gallery_title', x.title)), '[]'::jsonb)
FROM (SELECT s.folder, s.file_count, g.id AS gid, g.title
  FROM cg_sets s JOIN cg_galleries g ON g.id = s.gallery_id
  ORDER BY g.title, s.position LIMIT 500) x`

// serveFolders answers GET /admin/folders: with ?name= it checks one folder,
// without it lists the folders galleries already use.
func serveFolders(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	if names, ok := r.Query["name"]; ok && len(names) > 0 {
		info, items, err := checkFolder(names[0])
		if err != nil {
			return unavailable()
		}
		if msg := folderRefusal(info); msg != "" {
			return jsonReply(http.StatusUnprocessableEntity, map[string]any{"ok": false, "error": msg, "folder": info})
		}
		files := make([]map[string]string, 0, pickerFiles)
		for _, it := range items[:min(len(items), pickerFiles)] {
			files = append(files, map[string]string{"id": it.ID, "filename": it.Filename})
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "folder": info, "files": files})
	}
	var folders json.RawMessage
	if err := dbJSON(sqlFolderList, &folders); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "folders": folders})
}
