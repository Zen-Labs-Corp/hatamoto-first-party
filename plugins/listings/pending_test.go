package main

import (
	"strings"
	"testing"
	"time"
)

func TestEntrySlug(t *testing.T) {
	for _, c := range []struct {
		name string
		id   int64
		want string
	}{
		{"Senior product designer", 12, "senior-product-designer-12"},
		{"  --Café & Co!! ", 3, "caf-co-3"},
		{"🙂🙂", 5, "entry-5"},
		{"", 6, "entry-6"},
	} {
		if got := entrySlug(c.name, c.id); got != c.want {
			t.Errorf("entrySlug(%q) = %q, want %q", c.name, got, c.want)
		}
	}
	long := entrySlug(strings.Repeat("a", 200), 7)
	if long != strings.Repeat("a", 60)+"-7" {
		t.Errorf("long slug = %q", long)
	}
	if got := entrySlug(strings.Repeat("ab ", 40), 7); strings.Contains(got, "--") || len(got) > 63 {
		t.Errorf("capped slug = %q", got)
	}
}

func TestSlugPendingID(t *testing.T) {
	for _, n := range []string{"Senior product designer", "x", "🙂"} {
		if id, ok := slugPendingID(entrySlug(n, 41)); !ok || id != 41 {
			t.Errorf("round trip %q: %d %v", n, id, ok)
		}
	}
	for _, bad := range []string{"abc", "x-", "", "x-1234567890123456789", "x-0", "x-1a", "-"} {
		if _, ok := slugPendingID(bad); ok {
			t.Errorf("slugPendingID(%q) accepted", bad)
		}
	}
	if pendingKey(9) != "pending:9" {
		t.Error("pendingKey")
	}
}

func TestStrictLink(t *testing.T) {
	for v, want := range map[string]bool{
		"https://jobs.example/apply":                     true,
		"https://jobs.example/a?b=1#c":                   true,
		"http://x.example":                               false,
		"https://Jobs.example":                           false,
		"https://1.2.3.4/a":                              false,
		"https://x.example:8443":                         false,
		"https://u:p@x.example":                          false,
		"https://x.example/cv.pdf":                       false,
		"https://x.example/cv.PDF?x=1":                   false,
		`https://x.example/a"b`:                          false,
		"https://localhost":                              false,
		"https://x.example/a b":                          false,
		"https://x.example/a](b":                         false,
		"https://x.example/?u=https://y":                 false,
		"https://":                                       false,
		"":                                               false,
		"https://x.example/" + strings.Repeat("a", 2100): false,
	} {
		if got := strictLink(v); got != want {
			t.Errorf("strictLink(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestWaitReason(t *testing.T) {
	urls := []string{"apply_url", "site"}
	create := func(name string, attrs map[string]any) string {
		return waitReason("create", name, attrs, urls, nil)
	}
	for _, c := range []struct {
		label string
		name  string
		attrs map[string]any
		want  string
	}{
		{"plain", "Designer", map[string]any{"hours": "Doors: 7pm"}, ""},
		{"colon", "Designer", map[string]any{"hours": "Salary:55k"}, "link"},
		{"www", "Designer", map[string]any{"body": "see www.x.example"}, "link"},
		{"path", "Designer", map[string]any{"body": "/apply"}, "link"},
		{"file", "Designer", map[string]any{"body": "cv.pdf"}, "link"},
		{"nested", "Designer", map[string]any{"list": []any{"ok", "https://x.example"}}, "link"},
		{"string list", "Designer", map[string]any{"list": []string{"ok", "www.x.example"}}, "link"},
		{"name link", "see https://x.example", nil, "link"},
		{"strict apply", "Designer", map[string]any{"apply_url": "https://jobs.example/a"}, ""},
		{"empty apply", "Designer", map[string]any{"apply_url": ""}, ""},
		{"http apply", "Designer", map[string]any{"apply_url": "http://x.example"}, "link"},
		{"other url", "Designer", map[string]any{"site": "https://jobs.example/a"}, "link"},
		{"other url empty", "Designer", map[string]any{"site": ""}, ""},
		{"escaped img", "Designer", map[string]any{"body": "<p>&lt;img src=x onerror=alert(2)&gt;</p>"}, "image_markup"},
		{"name markdown image", "Dev ![x](y)", nil, "image_markup"},
		{"escaped anchor", "Designer", map[string]any{"body": "<p>&lt;a href=tickets&gt;x&lt;/a&gt;</p>"}, "link"},
		{"media path", "Designer", map[string]any{"body": "see /media/a.jpg"}, "link"},
		{"markdown link", "Designer", map[string]any{"body": "read [this](notes)"}, "link"},
		{"image in map key", "Designer", map[string]any{"extra": map[string]any{"<img src=x>": ""}}, "image_markup"},
		{"image in apply_url", "Designer", map[string]any{"apply_url": "https://jobs.example/url(a)"}, "image_markup"},
		{"clean body with apply", "Designer", map[string]any{"body": "<p>Hello</p><h2>Title</h2>", "apply_url": "https://jobs.example/a"}, ""},
	} {
		if got := create(c.name, c.attrs); got != c.want {
			t.Errorf("%s: %q, want %q", c.label, got, c.want)
		}
	}
	live := map[string]any{"body": "old", "valid_through": "2026-01-01", "salary_min": 10.0}
	for _, c := range []struct {
		label string
		attrs map[string]any
		want  string
	}{
		{"rule field only", map[string]any{"valid_through": "2026-02-01"}, ""},
		{"status change", map[string]any{"status": "open"}, "text_edit"},
		{"body", map[string]any{"body": "new"}, "text_edit"},
		{"apply_url", map[string]any{"apply_url": "https://jobs.example/a"}, "text_edit"},
		{"unchanged", map[string]any{"body": "old", "salary_min": 10}, ""},
	} {
		if got := waitReason("edit", "Designer", c.attrs, urls, live); got != c.want {
			t.Errorf("edit %s: %q, want %q", c.label, got, c.want)
		}
	}
}

func TestHoldReason(t *testing.T) {
	for _, c := range []struct {
		hold      string
		published bool
		want      string
	}{
		{"none", false, ""}, {"none", true, ""},
		{"first", false, "first_post"}, {"first", true, ""},
		{"all", false, "all_posts"}, {"all", true, "all_posts"},
	} {
		if got := holdReason(c.hold, c.published); got != c.want {
			t.Errorf("holdReason(%s, %v) = %q, want %q", c.hold, c.published, got, c.want)
		}
	}
}

func TestRenewDate(t *testing.T) {
	today := time.Date(2026, 12, 17, 15, 4, 0, 0, time.UTC)
	for _, c := range []struct {
		current string
		days    int
		want    string
	}{
		{"2026-01-01", 30, "2027-01-16"},
		{"2027-02-01", 30, "2027-03-03"},
		{"", 10, "2026-12-27"},
		{"junk", 10, "2026-12-27"},
		{"2026-12-17", 1, "2026-12-18"},
	} {
		if got := renewDate(today, c.current, c.days); got != c.want {
			t.Errorf("renewDate(%q, %d) = %q, want %q", c.current, c.days, got, c.want)
		}
	}
}

// The end date of an entry is a UTC day, whatever the time zone of the session.
func TestPendingSQLUsesTheUTCDate(t *testing.T) {
	for name, sql := range map[string]string{"expire": expireSQL, "link": linkPostSQL, "entries": entriesSQL} {
		if strings.Contains(sql, "current_date") || !strings.Contains(sql, "(now() AT TIME ZONE 'UTC')::date") {
			t.Errorf("%s SQL does not use the UTC date", name)
		}
	}
}

// Without a credit plan for sale the seam allows the spend and writes nothing.
func TestSpendAllowanceWithoutCreditPlans(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "false", nil }
	if id, ok := spendAllowance(1, "renew", "e", 2); id != 0 || !ok {
		t.Errorf("spendAllowance = %d, %v; want 0, true", id, ok)
	}
	for _, c := range h.dbCalls() {
		if !strings.Contains(c.sql, "EXISTS") {
			t.Errorf("unexpected SQL: %.60s", c.sql)
		}
	}
}
