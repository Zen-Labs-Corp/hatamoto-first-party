package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// maxSets is the most sets one gallery has.
const maxSets = 20

// galleryInput is the create and update body; unknown keys are refused (decodeBody).
type galleryInput struct {
	Title        string   `json:"title"`
	ClientName   string   `json:"client_name"`
	ClientEmail  string   `json:"client_email"`
	Date         string   `json:"date"`           // YYYY-MM-DD or ""
	Sets         []string `json:"sets"`           // folder names in order, 1 to 20
	CoverMediaID string   `json:"cover_media_id"` // "" or a file of the sets
	Access       string   `json:"access"`         // password|email|both|link
	Password     string   `json:"password"`
	Downloads    string   `json:"downloads"` // all|favourites|none
	PIN          string   `json:"pin"`
	PickLimit    int      `json:"pick_limit"` // 0 to 10000
	ClosesOn     string   `json:"closes_on"`  // YYYY-MM-DD or "" (never)
	Message      string   `json:"message"`
}

// needsPassword reports whether the access mode asks for a password.
func needsPassword(access string) bool { return access == "password" || access == "both" }

// validDay reports whether s is an empty string or a YYYY-MM-DD date.
func validDay(s string) bool {
	if s == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// validate trims the text fields and returns the first owner-facing problem,
// or "". A password is required on create when the access mode asks for one;
// a blank password or PIN is allowed (none on create, keep on update).
func (in *galleryInput) validate(create bool) string {
	in.Title = strings.TrimSpace(in.Title)
	in.ClientName = strings.TrimSpace(in.ClientName)
	in.ClientEmail = strings.TrimSpace(in.ClientEmail)
	in.CoverMediaID = strings.TrimSpace(in.CoverMediaID)
	for i := range in.Sets {
		in.Sets[i] = strings.TrimSpace(in.Sets[i])
	}
	switch {
	case in.Title == "" || utf8.RuneCountInString(in.Title) > 200:
		return "The title is 1 to 200 characters."
	case utf8.RuneCountInString(in.ClientName) > 200:
		return "The client name is at most 200 characters."
	case in.ClientEmail != "" && !looksLikeEmail(in.ClientEmail):
		return "The client email is not an email address."
	case !validDay(in.Date):
		return "The date must be YYYY-MM-DD."
	case !validDay(in.ClosesOn):
		return "The closing date must be YYYY-MM-DD."
	case in.Date != "" && in.ClosesOn != "" && in.ClosesOn < in.Date:
		return "The gallery cannot close before its date."
	case len(in.Sets) < 1 || len(in.Sets) > maxSets:
		return "Pick 1 to 20 folders."
	case len(in.CoverMediaID) > 200:
		return "The cover file is not valid."
	case in.Access != "password" && in.Access != "email" && in.Access != "both" && in.Access != "link":
		return "Pick how visitors get in: password, email, both or link."
	case create && needsPassword(in.Access) && in.Password == "":
		return "A password is required for this door."
	case in.Password != "" && !validPassword(in.Password):
		return "The password is 6 to 128 characters without control characters."
	case in.Downloads != "all" && in.Downloads != "favourites" && in.Downloads != "none":
		return "Downloads must be all, favourites or none."
	case in.PIN != "" && !validPIN(in.PIN):
		return "The PIN is exactly 4 digits."
	case in.PIN != "" && in.Downloads == "none":
		return "A PIN protects downloads, so downloads must be on."
	case in.PickLimit < 0 || in.PickLimit > 10000:
		return "The pick limit is 0 to 10000."
	case utf8.RuneCountInString(in.Message) > 2000:
		return "The note is at most 2000 characters."
	}
	for _, r := range in.Message {
		if unicode.IsControl(r) && r != '\n' {
			return "The note is plain text."
		}
	}
	seen := map[string]bool{}
	for _, s := range in.Sets {
		if k := folderKey(s); seen[k] {
			return fmt.Sprintf("The folder \"%s\" is listed twice.", s)
		} else {
			seen[k] = true
		}
	}
	return ""
}

// checkSets runs checkFolder for each set. It returns the first refusal, or a
// folder used by a gallery other than self, as a message; err is a host failure.
// files holds every media id of the sets; items holds the files of each set by folderKey.
func checkSets(names []string, self int64) (infos []folderInfo, files map[string]bool, items map[string][]mediaItem, msg string, err error) {
	for _, n := range names {
		if !folderName.MatchString(n) {
			return nil, nil, nil, folderRefusal(folderInfo{Name: n}), nil
		}
	}
	files = map[string]bool{}
	items = map[string][]mediaItem{}
	for _, n := range names {
		info, list, err := checkFolder(n)
		if err != nil {
			return nil, nil, nil, "", err
		}
		if m := folderRefusal(info); m != "" {
			return nil, nil, nil, m, nil
		}
		if info.UsedBy != nil && info.UsedBy.ID != self {
			return nil, nil, nil, folderInUse(info.UsedBy.Title), nil
		}
		for _, it := range list {
			files[it.ID] = true
		}
		items[folderKey(info.Name)] = list
		infos = append(infos, info)
	}
	return infos, files, items, "", nil
}

// folderInUse is the message for a folder that another gallery holds.
func folderInUse(title string) string {
	return fmt.Sprintf("This folder is already in \"%s\". A folder can be in one gallery only.", title)
}

// setRow is one set as the insert statements read it.
type setRow struct {
	Folder    string `json:"folder"`
	FolderKey string `json:"folder_key"`
	SetKey    string `json:"set_key"`
	Label     string `json:"label"`
	Position  int    `json:"position"`
	FileCount int    `json:"file_count"`
}

// setsJSON builds the sets as JSON text for jsonb_to_recordset: the label is
// the folder name without its leading slash, set_key a slug that gets a -2,
// -3 suffix on a clash inside the gallery, positions count from 1.
func setsJSON(infos []folderInfo) string {
	rows := make([]setRow, 0, len(infos))
	taken := map[string]bool{}
	for i, f := range infos {
		label := strings.TrimPrefix(f.Name, "/")
		base := setKey(f.Name)
		key := base
		for n := 2; taken[key]; n++ {
			suffix := "-" + strconv.Itoa(n)
			key = strings.TrimRight(base[:min(len(base), 61-len(suffix))], "-") + suffix
		}
		taken[key] = true
		rows = append(rows, setRow{Folder: label, FolderKey: folderKey(f.Name), SetKey: key, Label: label, Position: i + 1, FileCount: f.Count})
	}
	b, _ := json.Marshal(rows)
	return string(b)
}

// sqlGalleryInsert inserts a gallery and its sets in one statement and
// returns the gallery id once per set. $1 code, $2 title, $3 client_name,
// $4 client_email, $5 gallery_date (” = none), $6 access, $7 password_hash
// (null = none), $8 downloads, $9 pin_hash (null = none), $10 pick_limit,
// $11 closes_on (” = never), $12 cover_media_id (” = none), $13 message,
// $14 sets as JSON text.
const sqlGalleryInsert = `WITH g AS (
  INSERT INTO cg_galleries (code, title, client_name, client_email, gallery_date, access, password_hash,
    downloads, pin_hash, pick_limit, closes_on, cover_media_id, message)
  VALUES ($1, $2, $3, $4, NULLIF($5, '')::date, $6, $7::text, $8, $9::text, $10, NULLIF($11, '')::date, NULLIF($12, ''), $13)
  RETURNING id)
INSERT INTO cg_sets (gallery_id, folder, folder_key, set_key, label, position, file_count)
SELECT g.id, s.folder, s.folder_key, s.set_key, s.label, s.position, s.file_count
FROM g, jsonb_to_recordset($14::jsonb) AS s(folder text, folder_key text, set_key text, label text, position int, file_count int)
RETURNING gallery_id`

// sqlGalleryEntry links the entry to the gallery. $1 id, $2 entry_id.
const sqlGalleryEntry = `UPDATE cg_galleries SET entry_id = $2, updated_at = now() WHERE id = $1`

// sqlGalleryEntryURL stores the published address of the entry. $1 id, $2 url (null = none).
const sqlGalleryEntryURL = `UPDATE cg_galleries SET entry_url = $2::text WHERE id = $1`

// sqlGalleryDelete deletes a gallery; every other table cascades. $1 id.
const sqlGalleryDelete = `DELETE FROM cg_galleries WHERE id = $1`

// hashOrNil hashes s, or returns nil for an empty s.
func hashOrNil(s string) (any, error) {
	if s == "" {
		return nil, nil
	}
	return hashSecret(s)
}

// isFolderClash reports whether a database error is the folder_key unique
// violation. The text is only matched, never logged or returned.
func isFolderClash(err error) bool {
	return err != nil && strings.Contains(err.Error(), "cg_sets_folder_key_key")
}

// insertGallery runs sqlGalleryInsert and returns the new id.
func insertGallery(code string, in *galleryInput, passHash, pinHash any, sets string) (int64, error) {
	var id int64
	err := dbJSON(sqlGalleryInsert, &id, code, in.Title, in.ClientName, in.ClientEmail, in.Date, in.Access,
		passHash, in.Downloads, pinHash, in.PickLimit, in.ClosesOn, in.CoverMediaID, in.Message, sets)
	return id, err
}

// pinRequiredMsg is the owner message when the default asks for a PIN and none is set.
const pinRequiredMsg = "Set a 4-digit PIN or turn downloads off. Your setting asks for a PIN before full-size downloads."

// pinMissing reports whether default_pin_full is on, downloads are on and the
// gallery would have no PIN: none typed and none stored (hasPIN).
func pinMissing(in *galleryInput, hasPIN bool) bool {
	return in.Downloads != "none" && in.PIN == "" && !hasPIN && loadSettings().DefaultPinFull
}

// serveGalleryCreate answers POST /admin/galleries: validate, check the
// folders, insert the gallery with its sets, create and publish the entry,
// link it. Any failure after the insert removes what was made.
func serveGalleryCreate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var in galleryInput
	if decodeBody(r, &in) != "" {
		return badRequest("bad request")
	}
	if msg := in.validate(true); msg != "" {
		return badRequest(msg)
	}
	if pinMissing(&in, false) {
		return badRequest(pinRequiredMsg)
	}
	infos, files, items, msg, err := checkSets(in.Sets, 0)
	if err != nil {
		return unavailable()
	}
	if msg != "" {
		return unprocessable(msg)
	}
	if in.CoverMediaID != "" && !files[in.CoverMediaID] {
		return unprocessable("The cover file is not in the chosen folders.")
	}
	var passHash any
	if needsPassword(in.Access) {
		if passHash, err = hashOrNil(in.Password); err != nil {
			return unavailable()
		}
	}
	pinHash, err := hashOrNil(in.PIN)
	if err != nil {
		return unavailable()
	}
	sets := setsJSON(infos)
	for attempt := 0; ; attempt++ {
		code, err := newCode()
		if err != nil {
			return unavailable()
		}
		id, err := insertGallery(code, &in, passHash, pinHash, sets)
		if isFolderClash(err) {
			return failReply(http.StatusConflict, "This folder is already in another gallery. A folder can be in one gallery only.")
		}
		if err != nil {
			return unavailable()
		}
		if err := syncFiles(id, items); err != nil {
			_ = dbExec(sqlGalleryDelete, id)
			return unavailable()
		}
		entryID, entryURL, err := createEntry(code, func(entryID string) error { return dbExec(sqlGalleryEntry, id, entryID) })
		if err != nil && entryID != "" && deleteEntry(entryID) != nil {
			// The entry could not be removed: keep the linked row so the
			// owner's Delete cleans up both.
			return unavailable()
		}
		switch {
		case err == errSlugTaken && attempt == 0:
			_ = dbExec(sqlGalleryDelete, id)
			continue
		case err == errURLPattern:
			_ = dbExec(sqlGalleryDelete, id)
			return unprocessable(urlPatternMsg)
		case err != nil:
			_ = dbExec(sqlGalleryDelete, id)
			if hostCode(err) == string(sdk.ErrRateLimited) {
				return failReply(http.StatusTooManyRequests, "Too many galleries at once. Wait a minute and try again.")
			}
			return unavailable()
		}
		storeEntryURL(id, entryURL)
		return jsonReply(http.StatusCreated, map[string]any{"ok": true, "id": id, "code": code, "path": "/g/" + code})
	}
}
