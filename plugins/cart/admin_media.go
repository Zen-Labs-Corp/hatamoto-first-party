package main

import (
	"regexp"
	"strconv"

	"hatamoto.dev/sdk"
)

// The file picker of the Products screen: one page of the private files in a
// media folder. Core hides nothing here, so the filter is ours.

const (
	mediaPageSize  = 50
	maxMediaOffset = 10000
)

// mediaFolderRe is a folder as core names it: one level, an optional leading
// slash, up to 60 letters, digits, spaces, hyphens or underscores. The empty
// text is every folder.
var mediaFolderRe = regexp.MustCompile(`^(/?[A-Za-z0-9 _-]{1,60})?$`)

// mediaListed is what media.list answers.
type mediaListed struct {
	Items []mediaItem `json:"items"`
}

// pickerItem is one file as the picker shows it.
type pickerItem struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
	MimeType string `json:"mime_type"`
	FileSize int64  `json:"file_size"`
}

// serveMediaPicker answers GET /admin/media?folder=&offset=: one page of
// private files, owner only. next is the offset of the following page, or 0
// when this one was the last.
func serveMediaPicker(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	folder := firstQuery(r, "folder")
	if !mediaFolderRe.MatchString(folder) {
		return failReply(400, "bad request")
	}
	offset := 0
	if v := firstQuery(r, "offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > maxMediaOffset {
			return failReply(400, "bad request")
		}
		offset = n
	}
	var res mediaListed
	args := map[string]any{"limit": mediaPageSize, "offset": offset}
	if folder != "" {
		args["folder"] = folder
	}
	if err := callHost(sdk.FnMediaList, args, &res); err != nil {
		logStep("media list", err)
		return unavailable()
	}
	items := []pickerItem{}
	for _, it := range res.Items {
		if it.private() {
			items = append(items, pickerItem{ID: it.ID, Filename: it.Filename, MimeType: it.MimeType, FileSize: it.FileSize})
		}
	}
	next := 0
	if len(res.Items) == mediaPageSize && offset+mediaPageSize <= maxMediaOffset {
		next = offset + mediaPageSize
	}
	return jsonReply(200, map[string]any{"ok": true, "items": items, "next": next})
}
