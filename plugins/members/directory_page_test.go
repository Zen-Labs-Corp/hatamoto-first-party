package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const dirSettings = `{"directory_enabled":true,"directory_fields":[` +
	`{"key":"sector","label":"Sector","kind":"select","options":["merchant","maker"],"visibility":"public","filter":true},` +
	`{"key":"contacts","label":"Contacts","kind":"text","visibility":"members"},` +
	`{"key":"site","label":"Site","kind":"url","visibility":"public"},` +
	`{"key":"mail","label":"Email","kind":"email","visibility":"public"}]}`

func dirRows(n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"member_id":%d,"slug":"m-%d","name":"Member %d","since":2020,"tier":"pro"}`, i+1, i+1, i+1)
	}
	return fmt.Sprintf(`{"count":%d,"rows":[%s]}`, n, strings.Join(rows, ","))
}

// directoryHost fakes the statements of a directory view with n listings.
func directoryHost(t *testing.T, n int, values string) *fakeHost {
	h := newFakeHost(t)
	useClock(t, time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	h.settings = dirSettings
	h.db[sqlDirectoryPage] = func([]any) (string, int64, error) { return dirRows(n), 0, nil }
	h.db[sqlDirectoryValues] = func([]any) (string, int64, error) { return values, 0, nil }
	h.db[sqlDirectoryTiers] = func([]any) (string, int64, error) { return `[{"slug":"pro","name":"Business"}]`, 0, nil }
	return h
}

func findBlock(p sdk.PageContext, typ string) *sdk.Block {
	for i := range p.Blocks {
		if p.Blocks[i].Type == typ {
			return &p.Blocks[i]
		}
	}
	return nil
}

func TestDirectoryOffIsInert(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"directory_enabled":false}`
	in := sdk.PageContext{Path: "/directory", Query: map[string]string{"q": "x"}, Blocks: []sdk.Block{{ID: "b", Type: directoryType}}}
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != directoryType || out.Blocks[0].Content != nil {
		t.Fatalf("page changed: %+v %v", out, err)
	}
	if len(h.calls) != 1 || h.calls[0].fn != sdk.FnSettingsGet {
		t.Errorf("calls %+v", h.calls)
	}
}

func TestDirectoryFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.settings = dirSettings
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
	out, err := pageFilter(sdk.PageContext{Path: "/directory"})
	if err != nil || out.Path != "/directory" {
		t.Fatalf("%v", err)
	}
}

func TestDirectoryListsPage(t *testing.T) {
	directoryHost(t, 2, `[{"member_id":1,"key":"sector","value":"merchant"},{"member_id":1,"key":"contacts","value":"SECRET"},{"member_id":2,"key":"sector","value":"maker"}]`)
	out, _ := pageFilter(sdk.PageContext{Path: "/directory", Blocks: []sdk.Block{{ID: "b", Type: directoryType, Title: "T"}},
		Query: map[string]string{"q": "oak", "f1": "merchant", "letter": "H", "page": "2", "type": "nope", "f2": "x"}})
	b := findBlock(out, directoryType)
	if b == nil || b.ID != "b" {
		t.Fatalf("blocks %+v", out.Blocks)
	}
	c := b.Content
	res := c["results"].([]map[string]any)
	if len(res) != 2 || res[0]["line"] != "merchant · Business" || res[0]["href"] != "/directory?member=m-1" {
		t.Errorf("results %+v", res)
	}
	if strings.Contains(fmt.Sprint(c), "SECRET") {
		t.Error("members-only value leaked")
	}
	if c["query"] != "oak" || c["page"] != 2 || c["pages"] != 1 || c["has_pages"] != false || c["title"] != "Find a member" || c["count_text"] != "2 members match" {
		t.Errorf("content %+v", c)
	}
	letters := c["letters"].([]map[string]any)
	if letters[7]["href"] != "/directory?f1=merchant&q=oak" || letters[7]["on"] != true {
		t.Errorf("the chosen letter should clear itself: %+v", letters[7])
	}
	if letters[0]["href"] != "/directory?f1=merchant&letter=A&q=oak" {
		t.Errorf("letter A %+v", letters[0])
	}
}

func TestDirectoryMembersModeLocks(t *testing.T) {
	h := directoryHost(t, 1, `[]`)
	h.settings = strings.Replace(dirSettings, `"directory_enabled":true`, `"directory_enabled":true,"directory_mode":"members"`, 1)
	out, _ := pageFilter(sdk.PageContext{Path: "/directory"})
	b := findBlock(out, directoryType)
	if b == nil || b.Content["locked"] != true || b.Content["results"] != nil {
		t.Fatalf("%+v", out.Blocks)
	}
	for _, c := range h.dbCalls() {
		t.Errorf("a locked view made a db call: %.60s", c.sql)
	}
}

func TestDirectoryQueryBudget(t *testing.T) {
	var counts []int
	for _, n := range []int{0, 1, 48} {
		h := directoryHost(t, n, `[]`)
		pageFilter(sdk.PageContext{Path: "/directory"})
		counts = append(counts, len(h.calls))
	}
	if counts[0] > counts[1] || counts[1] != counts[2] {
		t.Errorf("host calls vary with the result count: %v", counts)
	}
}

func TestDirectoryProfile(t *testing.T) {
	profile := `[{"member_id":7,"slug":"oak-co","name":"Oak Co","since":2019,"tier":"pro"}]`
	vals := `[{"member_id":7,"key":"sector","value":"maker"},{"member_id":7,"key":"site","value":"https://oak.example"},` +
		`{"member_id":7,"key":"mail","value":"a@b.example"},{"member_id":7,"key":"contacts","value":"SECRET"}]`
	h := directoryHost(t, 0, vals)
	h.db[sqlDirectoryProfile] = func(a []any) (string, int64, error) {
		if a[2] == "oak-co" {
			return profile, 0, nil
		}
		return `[]`, 0, nil
	}
	in := sdk.PageContext{Path: "/directory", Blocks: []sdk.Block{{ID: "d", Type: directoryType}}, Query: map[string]string{"member": "oak-co"}}
	out, _ := pageFilter(in)
	if findBlock(out, directoryType) != nil || len(out.Blocks) != 1 {
		t.Fatalf("directory block still there: %+v", out.Blocks)
	}
	c := findBlock(out, profileType).Content
	text := fmt.Sprint(c)
	if c["name"] != "Oak Co" || c["tier"] != "Business" || c["members_only_hidden"] != true || strings.Contains(text, "SECRET") {
		t.Errorf("profile %+v", c)
	}
	if !strings.Contains(text, "https://oak.example") || strings.Contains(text, "a@b.example") {
		t.Errorf("anonymous view of url/email: %v", text)
	}
	// Every kind of absent profile answers the same.
	var want string
	for i, slug := range []string{"lapsed-or-hidden", "ghost", "../x"} {
		in.Query = map[string]string{"member": slug}
		o, _ := pageFilter(in)
		got := fmt.Sprint(findBlock(o, profileType).Content)
		if findBlock(o, profileType).Content["not_listed"] != true {
			t.Errorf("%s: %s", slug, got)
		}
		if i == 0 {
			want = got
		} else if got != want {
			t.Errorf("not_listed differs: %q vs %q", got, want)
		}
	}
}

func TestDirectoryProfileWithoutBlockAppends(t *testing.T) {
	h := directoryHost(t, 0, `[]`)
	h.db[sqlDirectoryProfile] = func([]any) (string, int64, error) { return `[]`, 0, nil }
	out, _ := pageFilter(sdk.PageContext{Path: "/directory", Query: map[string]string{"member": "x"}})
	if len(out.Blocks) != 1 || out.Blocks[0].Type != profileType {
		t.Errorf("%+v", out.Blocks)
	}
}

func TestDirectoryMembersSeeMembersOnly(t *testing.T) {
	d := normaliseFields([]directoryField{{Key: "contacts", Label: "Contacts", Kind: "text", Visibility: "members"}})
	h := directoryHost(t, 0, `[{"member_id":7,"key":"contacts","value":"VISIBLE"}]`)
	h.db[sqlDirectoryProfile] = func([]any) (string, int64, error) {
		return `[{"member_id":7,"slug":"oak-co","name":"Oak","since":null,"tier":""}]`, 0, nil
	}
	c := profileContent("oak-co", dirViewer{MemberID: 1, Current: true}, d, settings{})
	if !strings.Contains(fmt.Sprint(c), "VISIBLE") || c["members_only_hidden"] != nil {
		t.Errorf("%+v", c)
	}
}

func TestInitialsSkipPunctuation(t *testing.T) {
	for in, want := range map[string]string{
		"Ash & Kiln": "AK", "Oak Co": "OC", "Calder Woodworks Ltd": "CW", "  (the) Mill": "TM",
		"Élan": "É", "7 Seas": "7S", "& ": "", "": "",
	} {
		if got := initials(in); got != want {
			t.Errorf("initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDirCountText(t *testing.T) {
	for n, want := range map[int]string{0: "0 members match", 1: "1 member matches", 7: "7 members match"} {
		if got := dirCountText(n); got != want {
			t.Errorf("dirCountText(%d) = %q, want %q", n, got, want)
		}
	}
}
