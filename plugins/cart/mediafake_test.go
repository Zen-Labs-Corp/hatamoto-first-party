package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

// fakeMedia is a private media library for route tests: it answers media.get,
// media.list and media.sign the way core does for the rules the plugin relies
// on. Use example domains only.
type fakeMedia struct {
	items    map[string]fakeItem // id -> item
	signErr  error               // fails media.sign, e.g. an unavailable host
	signs    int                 // media.sign calls
	lastSign sdk.MediaSignArgs
	mu       sync.Mutex // guards signs and lastSign, so parallel clicks are safe
}

type fakeItem struct {
	Filename, PublicURL, Folder string
	Access                      map[string]any
}

func (it fakeItem) private() bool { return it.PublicURL == "" && it.Access == nil }

func hostErrorf(code, format string, a ...any) error {
	return &sdk.HostError{Code: code, Message: fmt.Sprintf(format, a...)}
}

// view is the JSON of one item as media.get and media.list return it.
func (m *fakeMedia) view(id string, it fakeItem) map[string]any {
	v := map[string]any{"id": id, "filename": it.Filename, "mime_type": "application/pdf", "file_size": 1234, "folder": it.Folder}
	if it.PublicURL != "" {
		v["public_url"] = it.PublicURL
	}
	if it.Access != nil {
		v["access"] = it.Access
	}
	return v
}

// reply copies v into out through JSON, as the host's answer reaches the plugin.
func reply(v, out any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// remarshal turns call arguments of any shape into a map.
func remarshal(args any) map[string]any {
	raw, _ := json.Marshal(args)
	var a map[string]any
	_ = json.Unmarshal(raw, &a)
	return a
}

// wrap returns a callHost that answers the media calls and passes the rest to inner.
func (m *fakeMedia) wrap(inner func(fn string, args, out any) error) func(fn string, args, out any) error {
	return func(fn string, args, out any) error {
		switch fn {
		case sdk.FnMediaGet:
			id, _ := remarshal(args)["id"].(string)
			it, ok := m.items[id]
			if !ok {
				return hostErrorf(sdk.ErrNotFound, "no such media")
			}
			return reply(m.view(id, it), out)
		case sdk.FnMediaList:
			a := remarshal(args)
			folder, _ := a["folder"].(string)
			limit, _ := a["limit"].(float64)
			offset, _ := a["offset"].(float64)
			ids := []string{}
			for id, it := range m.items {
				if folder == "" || it.Folder == folder {
					ids = append(ids, id)
				}
			}
			sort.Strings(ids)
			items := []map[string]any{}
			for i, id := range ids {
				if i >= int(offset) && (limit <= 0 || len(items) < int(limit)) {
					items = append(items, m.view(id, m.items[id]))
				}
			}
			return reply(map[string]any{"items": items, "total": len(ids)}, out)
		case sdk.FnMediaSign:
			return m.sign(args, out)
		}
		return inner(fn, args, out)
	}
}

// sign checks the arguments as core does: ttl 60..86400, distinct private ids,
// a filename without separators, quotes or control characters.
func (m *fakeMedia) sign(args, out any) error {
	var a sdk.MediaSignArgs
	if err := reply(args, &a); err != nil {
		return err
	}
	m.mu.Lock()
	m.signs++
	m.lastSign = a
	m.mu.Unlock()
	if m.signErr != nil {
		return m.signErr
	}
	if a.TTLSeconds < 60 || a.TTLSeconds > 86400 {
		return hostErrorf(sdk.ErrInvalidArgument, "ttl_s out of range")
	}
	if len(a.IDs) == 0 {
		return hostErrorf(sdk.ErrInvalidArgument, "no ids")
	}
	if n := len([]rune(a.Filename)); n > 200 || strings.ContainsFunc(a.Filename, func(r rune) bool {
		return r == '/' || r == '\\' || r == '"' || unicode.IsControl(r)
	}) {
		return hostErrorf(sdk.ErrInvalidArgument, "bad filename")
	}
	seen := map[string]bool{}
	links := make([]sdk.MediaLink, 0, len(a.IDs))
	for _, id := range a.IDs {
		it, ok := m.items[id]
		switch {
		case seen[id]:
			return hostErrorf(sdk.ErrInvalidArgument, "duplicate id")
		case !ok:
			return hostErrorf(sdk.ErrNotFound, "no such media")
		case !it.private():
			return hostErrorf(sdk.ErrInvalidArgument, "media is not private")
		}
		seen[id] = true
		links = append(links, sdk.MediaLink{ID: id, URL: "https://shop.example/-/pm/tok-" + id, ExpiresAt: now().Add(10 * time.Minute).UTC().Format("2006-01-02T15:04:05Z")})
	}
	return reply(links, out)
}

func TestFakeMediaSignRules(t *testing.T) {
	m := &fakeMedia{items: map[string]fakeItem{
		"11111111-1111-4111-8111-111111111111": {Filename: "guide.pdf"},
		"22222222-2222-4222-8222-222222222222": {Filename: "cover.png", PublicURL: "/media/cover.png"},
		"33333333-3333-4333-8333-333333333333": {Filename: "club.pdf", Access: map[string]any{"level": "member"}},
	}}
	call := m.wrap(func(string, any, any) error { return nil })
	sign := func(a sdk.MediaSignArgs) ([]sdk.MediaLink, error) {
		var links []sdk.MediaLink
		return links, call(sdk.FnMediaSign, a, &links)
	}
	code := func(err error) string {
		if he, ok := err.(*sdk.HostError); ok {
			return he.Code
		}
		return ""
	}
	private := "11111111-1111-4111-8111-111111111111"
	if links, err := sign(sdk.MediaSignArgs{IDs: []string{private}, Size: sdk.MediaSizeOriginal, TTLSeconds: 600, Download: true, Filename: "guide.pdf"}); err != nil || len(links) != 1 || !strings.HasPrefix(links[0].URL, "https://shop.example/-/pm/") {
		t.Fatalf("private sign = %+v %v", links, err)
	}
	for name, a := range map[string]sdk.MediaSignArgs{
		"public":   {IDs: []string{"22222222-2222-4222-8222-222222222222"}, TTLSeconds: 600},
		"gated":    {IDs: []string{"33333333-3333-4333-8333-333333333333"}, TTLSeconds: 600},
		"ttl":      {IDs: []string{private}, TTLSeconds: 30},
		"dup":      {IDs: []string{private, private}, TTLSeconds: 600},
		"filename": {IDs: []string{private}, TTLSeconds: 600, Filename: `a"b`},
	} {
		if _, err := sign(a); code(err) != sdk.ErrInvalidArgument {
			t.Errorf("%s: err = %v, want invalid_argument", name, err)
		}
	}
	var item map[string]any
	if err := call(sdk.FnMediaGet, map[string]any{"id": "99999999-9999-4999-8999-999999999999"}, &item); code(err) != sdk.ErrNotFound {
		t.Errorf("get of an unknown id = %v", err)
	}
	if m.signs != 6 {
		t.Errorf("signs = %d, want 6", m.signs)
	}
}
