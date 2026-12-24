package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// privateFiles returns n private media items.
func privateFiles(n int) []map[string]any {
	items := make([]map[string]any, n)
	for i := range items {
		items[i] = map[string]any{"id": "m" + strconv.Itoa(i), "filename": "f" + strconv.Itoa(i) + ".jpg", "mime_type": "image/jpeg"}
	}
	return items
}

// folderQuery runs GET /admin/folders?name=.
func folderQuery(t *testing.T, user *sdk.HTTPUser, name string) (int, map[string]any) {
	t.Helper()
	return adminGet(t, "/admin/folders", user, map[string][]string{"name": {name}})
}

// TestFolderPrivateAccepted checks a private folder is accepted with its count.
func TestFolderPrivateAccepted(t *testing.T) {
	h := newFakeHost(t)
	h.media = map[string][]map[string]any{"clients one": privateFiles(3)}
	code, body := folderQuery(t, asOwner, "/Clients One")
	folder, _ := body["folder"].(map[string]any)
	files, _ := body["files"].([]any)
	if code != 200 || body["ok"] != true || folder["count"] != float64(3) || folder["private"] != true || len(files) != 3 {
		t.Fatalf("%d %v", code, body)
	}
	for _, c := range h.calls {
		if c.sql != "" {
			assertGuardWords(t, c.sql)
		}
	}
}

// TestFolderRefused checks public, gated, mixed and empty folders are refused with the exact message.
func TestFolderRefused(t *testing.T) {
	public := "The folder \"%s\" is public. Only private folders can be gallery sets: make it private in Media first."
	cases := []struct {
		name  string
		items []map[string]any
		want  string
	}{
		{"pub", []map[string]any{{"id": "a", "filename": "a.jpg", "public_url": "/m/a.jpg"}}, public},
		{"gated", []map[string]any{{"id": "a", "filename": "a.jpg", "access": map[string]any{"mode": "login"}}}, public},
		{"mixed", []map[string]any{{"id": "a", "filename": "a.jpg"}, {"id": "b", "filename": "b.jpg", "public_url": "/m/b.jpg"}}, public},
		{"empty", nil, "No private files found in the folder \"%s\". Check the name in Media, or grant Private media on the Permissions tab."},
	}
	for _, c := range cases {
		h := newFakeHost(t)
		h.media = map[string][]map[string]any{c.name: c.items}
		code, body := folderQuery(t, asOwner, c.name)
		if code != 422 || body["ok"] != false || body["error"] != strings.Replace(c.want, "%s", c.name, 1) {
			t.Errorf("%s: %d %v", c.name, code, body)
		}
	}
}

// TestFolderPaging checks 250 files take three media.list calls of 100 and the picker gets 200.
func TestFolderPaging(t *testing.T) {
	h := newFakeHost(t)
	h.media = map[string][]map[string]any{"big": privateFiles(250)}
	code, body := folderQuery(t, asOwner, "big")
	files, _ := body["files"].([]any)
	if code != 200 || len(files) != 200 || body["folder"].(map[string]any)["count"] != float64(250) {
		t.Fatalf("%d %v", code, body)
	}
	if n := len(h.fnCalls(sdk.FnMediaList)); n != 3 {
		t.Errorf("media.list calls = %d", n)
	}
}

// TestCheckFolderClampedPages checks every file comes back once when the host clamps pages to 50 or 100.
func TestCheckFolderClampedPages(t *testing.T) {
	for _, clamp := range []int{50, 100} {
		for _, n := range []int{297, 600} {
			h := newFakeHost(t)
			h.mediaMax = clamp
			h.media = map[string][]map[string]any{"big": privateFiles(n)}
			info, items, err := checkFolder("big")
			if err != nil || info.Count != n || len(items) != n {
				t.Fatalf("clamp %d, %d files: count %d, items %d, %v", clamp, n, info.Count, len(items), err)
			}
			seen := map[string]bool{}
			for _, it := range items {
				if seen[it.ID] {
					t.Fatalf("clamp %d, %d files: %s twice", clamp, n, it.ID)
				}
				seen[it.ID] = true
			}
		}
	}
}

// TestFolderUsedByIgnoresCase checks the lookup key is lower case without a slash.
func TestFolderUsedByIgnoresCase(t *testing.T) {
	h := newFakeHost(t)
	h.media = map[string][]map[string]any{"clients one": privateFiles(1)}
	h.answer = func(c call) (string, error) {
		assertGuardWords(t, c.sql)
		if len(c.args) == 1 && c.args[0] == "clients one" {
			return `{"id":7,"title":"Smith"}`, nil
		}
		return "null", nil
	}
	_, body := folderQuery(t, asEditor, "/Clients ONE")
	used, _ := body["folder"].(map[string]any)["used_by"].(map[string]any)
	if used["id"] != float64(7) || used["title"] != "Smith" {
		t.Fatalf("%v", body)
	}
}

// TestFolderNilUserAndBadName checks a visitor-less call is refused before any host call, and a bad name too.
func TestFolderNilUserAndBadName(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := folderQuery(t, nil, "x"); code != http.StatusForbidden {
		t.Fatalf("nil user: %d", code)
	}
	h.noCalls()
	code, body := folderQuery(t, asOwner, "a/b")
	if code != 422 || body["error"] != "Folder names are 1 to 60 letters, digits, spaces, hyphens or underscores." {
		t.Fatalf("%d %v", code, body)
	}
	h.noCalls()
}

// TestFolderList checks the list without a name.
func TestFolderList(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		assertGuardWords(t, c.sql)
		return `[{"name":"A","count":2,"gallery_id":1,"gallery_title":"T"}]`, nil
	}
	code, body := adminGet(t, "/admin/folders", asEditor, nil)
	if f, _ := body["folders"].([]any); code != 200 || len(f) != 1 {
		t.Fatalf("%d %v", code, body)
	}
}
