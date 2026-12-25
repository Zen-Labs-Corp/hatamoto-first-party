package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDirectorySQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlDirectoryPage, sqlDirectoryProfile, sqlDirectoryValues, sqlDirectoryTiers, sqlListingOwn, sqlListingSave,
		sqlListingValuesReplace, sqlConsentGive, sqlConsentLatest, sqlListingWithdraw, sqlListingApprove, sqlSlugTaken} {
		assertGuardWords(t, q)
		if strings.Contains(q, "%!") || strings.Contains(q, "%[") {
			t.Errorf("unfilled format verb: %.80q", q)
		}
	}
}

// The current-plan fragment must say what holdsPaid says.
func TestCurrentPlanSQLMirrorsHoldsPaid(t *testing.T) {
	got := currentPlan("$1::timestamptz", "$2::int")
	for _, want := range []string{
		"m.status = 'active'",
		"IN ('trialing', 'active')",
		"m.plan_status = 'past_due' AND m.past_due_since IS NOT NULL AND m.past_due_since + make_interval(days => $2::int) > $1::timestamptz",
		"m.plan_status = 'canceled' AND m.current_period_end > $1::timestamptz",
		"m.comp_until > $1::timestamptz",
		"m.comp_tier IS NOT NULL AND m.comp_until IS NULL",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	for _, q := range []string{sqlDirectoryPage, sqlDirectoryProfile} {
		if !strings.Contains(q, got) || !strings.Contains(q, "l.state = 'listed'") {
			t.Errorf("a public read misses the listed or current-plan gate: %.100q", q)
		}
	}
}

func TestDirectoryPageArgs(t *testing.T) {
	clock := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	h := newFakeHost(t)
	var args []any
	h.db[sqlDirectoryPage] = func(a []any) (string, int64, error) {
		args = a
		return `{"count":1,"rows":[{"member_id":7,"slug":"acme","name":"Acme","since":2019,"tier":"pro"}]}`, 0, nil
	}
	d := normaliseFields([]directoryField{
		{Key: "sector", Kind: "select", Visibility: "public", Filter: true},
		{Key: "region", Kind: "select", Visibility: "public", Filter: true},
		{Key: "mail", Kind: "email", Visibility: "public"},
		{Key: "notes", Kind: "text", Visibility: "members"},
		{Key: "about", Kind: "text", Visibility: "public"},
	})
	page, err := loadDirectoryPage(dirQuery{Q: " 50%_off ", Type: "pro", Letter: "a", Page: 3, F1: "x", F2: "y"}, d, settings{DirectoryPageSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	if page.Count != 1 || len(page.Rows) != 1 || page.Rows[0].Name != "Acme" || *page.Rows[0].Since != 2019 {
		t.Errorf("page %+v", page)
	}
	want := []any{timeArg(clock), float64(7), `%50\%\_off%`, `["sector","region","about"]`, "pro", "A", "sector", "x", "region", "y", float64(10), float64(20)}
	if fmt.Sprint(args) != fmt.Sprint(want) {
		t.Errorf("args %v, want %v", args, want)
	}
	if strings.Contains(args[3].(string), "notes") || strings.Contains(args[3].(string), "mail") {
		t.Error("the search reads a members-only or email field")
	}
	// No filter slot, no filter.
	args = nil
	if _, err := loadDirectoryPage(dirQuery{F1: "x"}, normaliseFields(nil), settings{}); err != nil {
		t.Fatal(err)
	}
	if args[6] != "" || args[7] != "" || args[2] != "" || args[10] != float64(24) || args[11] != float64(0) {
		t.Errorf("args %v", args)
	}
}

func TestDirectoryValuesFilteredInGo(t *testing.T) {
	h := newFakeHost(t)
	var keysArg any
	h.db[sqlDirectoryValues] = func(a []any) (string, int64, error) {
		keysArg = a[1]
		// A buggy read returns a members-only value as well.
		return `[{"member_id":1,"key":"site","value":"https://a.example"},{"member_id":1,"key":"notes","value":"private"}]`, 0, nil
	}
	d := normaliseFields([]directoryField{{Key: "site", Kind: "url", Visibility: "public"}, {Key: "notes", Kind: "text", Visibility: "members"}})
	vals, err := loadDirectoryValues([]int64{1}, d, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if keysArg != `["site"]` || len(vals) != 1 || vals[0].Key != "site" {
		t.Errorf("keys %v, values %+v", keysArg, vals)
	}
	n := len(h.calls)
	if v, _ := loadDirectoryValues(nil, d, true, false); v != nil || len(h.calls) != n {
		t.Error("no listings must make no call")
	}
}

func TestDirectoryProfileLookup(t *testing.T) {
	h := newFakeHost(t)
	h.db[sqlDirectoryProfile] = func(a []any) (string, int64, error) {
		if a[2] == "acme" {
			return `[{"member_id":7,"slug":"acme","name":"Acme","since":null,"tier":""}]`, 0, nil
		}
		return `[]`, 0, nil
	}
	if p, err := loadDirectoryProfile("acme", settings{}); err != nil || p == nil || p.Since != nil {
		t.Errorf("%+v %v", p, err)
	}
	if p, err := loadDirectoryProfile("nobody", settings{}); err != nil || p != nil {
		t.Errorf("%+v %v", p, err)
	}
}

func TestUniqueSlug(t *testing.T) {
	h := newFakeHost(t)
	taken := map[string]bool{"acme-co": true, "acme-co-2": true}
	h.db[sqlSlugTaken] = func(a []any) (string, int64, error) { return fmt.Sprint(taken[a[0].(string)]), 0, nil }
	for name, want := range map[string]string{"Acme Co.": "acme-co-3", "Zeta  &  Sons": "zeta-sons", "日本": "member", "": "member"} {
		if got, err := uniqueSlug(name); err != nil || got != want {
			t.Errorf("%q -> %q (%v), want %q", name, got, err, want)
		}
	}
	long, _ := uniqueSlug(strings.Repeat("a", 200))
	if len(long) != 64 {
		t.Errorf("long slug has %d characters", len(long))
	}
	taken["member"] = true
	for i := 2; i <= 50; i++ {
		taken[fmt.Sprintf("member-%d", i)] = true
	}
	if _, err := uniqueSlug(""); !errors.Is(err, errSlugsExhausted) {
		t.Errorf("exhausted slugs: %v", err)
	}
}

// saveEnv fakes the statements saveListing runs and records their order.
type saveEnv struct {
	h       *fakeHost
	order   []string
	consent int    // version of the open consent, 0 = none
	saved   string // answer of sqlListingSave
	args    map[string][]any
}

func newSaveEnv(t *testing.T, consent int, saved string) *saveEnv {
	e := &saveEnv{h: newFakeHost(t), consent: consent, saved: saved, args: map[string][]any{}}
	rec := func(name string, cell string, n int64) dbHandler {
		return func(a []any) (string, int64, error) {
			e.order = append(e.order, name)
			e.args[name] = a
			return cell, n, nil
		}
	}
	e.h.db[sqlConsentLatest] = func(a []any) (string, int64, error) {
		e.order = append(e.order, "latest")
		return fmt.Sprintf(`{"version":%d}`, e.consent), 0, nil
	}
	e.h.db[sqlConsentGive] = rec("give", "", 1)
	e.h.db[sqlListingSave] = rec("save", saved, 0)
	e.h.db[sqlListingValuesReplace] = rec("values", "", 1)
	e.h.db[sqlSlugTaken] = rec("taken", "false", 0)
	e.h.db[sqlListingApprove] = rec("approve", "", 1)
	return e
}

func TestListingApproval(t *testing.T) {
	clock := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	vals := []listingValue{{Key: "sector", Value: "timber"}}

	t.Run("first listing waits while approval is on", func(t *testing.T) {
		e := newSaveEnv(t, 0, `{"state":"pending","slug":""}`)
		if err := saveListing(5, " Acme ", vals, true, settings{}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(e.order, ","); got != "latest,give,save,values" {
			t.Errorf("order %s", got)
		}
		if e.args["save"][1] != "Acme" || e.args["save"][2] != "pending" {
			t.Errorf("save args %v", e.args["save"])
		}
		if e.args["values"][1] != `[{"key":"sector","value":"timber"}]` {
			t.Errorf("values %v", e.args["values"])
		}
	})
	t.Run("approval off lists at once with a slug", func(t *testing.T) {
		off := false
		e := newSaveEnv(t, 0, `{"state":"listed","slug":""}`)
		if err := saveListing(5, "Acme Co", nil, true, settings{DirectoryApproval: &off}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(e.order, ","); got != "latest,give,save,values,taken,approve" {
			t.Errorf("order %s", got)
		}
		if e.args["save"][2] != "listed" || e.args["approve"][1] != "acme-co" || e.args["values"][1] != "[]" {
			t.Errorf("args %v %v %v", e.args["save"], e.args["approve"], e.args["values"])
		}
	})
	t.Run("edit of a listed listing stays listed and stamps changed_at", func(t *testing.T) {
		e := newSaveEnv(t, 1, `{"state":"listed","slug":"acme"}`)
		if err := saveListing(5, "Acme", vals, false, settings{}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(e.order, ","); got != "latest,save,values" {
			t.Errorf("order %s", got)
		}
		if e.args["save"][3] != timeArg(clock) {
			t.Errorf("changed_at argument %v", e.args["save"][3])
		}
		for _, want := range []string{"WHEN 'listed' THEN $4::timestamptz ELSE listings.changed_at", "WHEN 'declined' THEN $3::text ELSE listings.state"} {
			if !strings.Contains(sqlListingSave, want) {
				t.Errorf("save SQL misses %q", want)
			}
		}
	})
}

func TestListingConsentVersion(t *testing.T) {
	useClock(t, time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	// A raised wording version asks again and writes nothing without the tick.
	e := newSaveEnv(t, 1, `{"state":"listed","slug":"acme"}`)
	err := saveListing(5, "Acme", nil, false, settings{DirectoryConsentVersion: 2})
	if !errors.Is(err, errConsentNeeded) || strings.Join(e.order, ",") != "latest" {
		t.Errorf("err %v, order %v", err, e.order)
	}
	// With the tick the new version is recorded.
	e = newSaveEnv(t, 1, `{"state":"listed","slug":"acme"}`)
	if err := saveListing(5, "Acme", nil, true, settings{DirectoryConsentVersion: 2}); err != nil {
		t.Fatal(err)
	}
	if e.args["give"][1] != float64(2) {
		t.Errorf("consent args %v", e.args["give"])
	}
	// A first listing with no consent is refused.
	e = newSaveEnv(t, 0, "")
	if err := saveListing(5, "Acme", nil, false, settings{}); !errors.Is(err, errConsentNeeded) {
		t.Errorf("err %v", err)
	}
	// An empty or overlong name is refused before any call.
	e = newSaveEnv(t, 0, "")
	for _, name := range []string{"  ", strings.Repeat("é", 121)} {
		if err := saveListing(5, name, nil, true, settings{}); !errors.Is(err, errListingName) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	if len(e.order) != 0 {
		t.Errorf("calls made: %v", e.order)
	}
}

func TestListingWithdrawIsOneStatement(t *testing.T) {
	clock := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	h := newFakeHost(t)
	var args []any
	h.db[sqlListingWithdraw] = func(a []any) (string, int64, error) { args = a; return "", 1, nil }
	if err := withdrawListing(9); err != nil {
		t.Fatal(err)
	}
	if len(h.dbCalls()) != 1 || args[1] != timeArg(clock) {
		t.Errorf("calls %d, args %v", len(h.dbCalls()), args)
	}
	for _, want := range []string{"UPDATE listing_consents SET withdrawn_at", "DELETE FROM listing_values", "DELETE FROM listings"} {
		if !strings.Contains(sqlListingWithdraw, want) {
			t.Errorf("withdraw SQL misses %q", want)
		}
	}
	if strings.Contains(sqlListingWithdraw, "DELETE FROM listing_consents") {
		t.Error("the consent is proof and must stay")
	}
}
