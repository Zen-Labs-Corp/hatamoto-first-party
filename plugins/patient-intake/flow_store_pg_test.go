package main

import (
	"testing"
	"time"
)

var storeNow = time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)

// seedLiveForm inserts a live site-start form with a published definition
// and returns its id.
func seedLiveForm(t *testing.T, e *pgEnvT, slug string, siteStart bool) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO pti_forms (slug, title, status, site_start, retention_months, current_version) VALUES ($1, 'Intake form', 'live', $2, 12, 1)`, slug, siteStart)
	seed(t, e, `INSERT INTO pti_form_versions (form, version, definition, published_at) SELECT id, 1, $2::jsonb, now() FROM pti_forms WHERE slug = $1`,
		slug, `{"version":1,"steps":[{"title":"One","fields":[{"type":"text","key":"city","label":"City"}]}]}`)
	return count(t, e, `SELECT id FROM pti_forms WHERE slug = $1`, slug)
}

// newTokenDraft creates a site draft and returns the token and ids.
func newTokenDraft(t *testing.T, formID int64, at time.Time) (tok string, resp, person int64) {
	t.Helper()
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	resp, person, err = createSiteDraft(formID, 1, "Jane Smith", tokenHash(tok), at)
	if err != nil {
		t.Fatalf("createSiteDraft: %v", err)
	}
	return tok, resp, person
}

func TestPGCreateSiteDraftAndFlowByToken(t *testing.T) {
	e := openPG(t)
	formID := seedLiveForm(t, e, "new-visit", true)
	tok, resp, person := newTokenDraft(t, formID, storeNow)
	if resp == 0 || person == 0 {
		t.Fatalf("ids %d %d", resp, person)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_links WHERE response = $1 AND kind = 'site' AND token_hash = $2`, resp, tokenHash(tok)); n != 1 {
		t.Fatalf("%d links, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE source = 'site' AND status = 'started' AND draft_until = $1::timestamptz`, storeNow.Add(7*24*time.Hour).Format(time.RFC3339)); n != 1 {
		t.Fatalf("draft_until not seven days out")
	}

	f, err := flowByToken(tok)
	if err != nil || f == nil {
		t.Fatalf("flowByToken = %v, %v", f, err)
	}
	if f.Response != resp || f.Person != person || f.Form != formID || f.Status != "started" || f.PersonName != "Jane Smith" ||
		f.Title != "Intake form" || len(f.Def.Steps) != 1 || f.RetentionMonths != 12 || f.DraftUntil == nil || f.LinkExpires == nil || len(f.Saved) != 0 {
		t.Errorf("flow = %+v", f)
	}
	other, _ := newToken()
	if g, err := flowByToken(other); g != nil || err != nil {
		t.Errorf("other token = %v, %v", g, err)
	}
	if g, err := flowByToken("short"); g != nil || err != nil {
		t.Errorf("malformed token = %v, %v", g, err)
	}
}

func TestPGSaveStep(t *testing.T) {
	e := openPG(t)
	formID := seedLiveForm(t, e, "new-visit", true)
	tok, resp, _ := newTokenDraft(t, formID, storeNow)

	later := storeNow.Add(48 * time.Hour)
	for i, sealed := range []string{"sealed-one", "sealed-two"} {
		ok, err := saveStep(resp, 1, sealed, storeNow.Add(time.Duration(i)*48*time.Hour))
		if err != nil || !ok {
			t.Fatalf("saveStep %d = %v, %v", i, ok, err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1`, resp); n != 1 {
		t.Errorf("%d step rows, want 1", n)
	}
	f, err := flowByToken(tok)
	if err != nil || f == nil || f.Saved[1] != "sealed-two" {
		t.Fatalf("flow after save = %+v, %v", f, err)
	}
	want := later.Add(7 * 24 * time.Hour)
	if !f.DraftUntil.Equal(want) || !f.LinkExpires.Equal(want) {
		t.Errorf("draft_until %v, link expires %v, want %v", f.DraftUntil, f.LinkExpires, want)
	}

	// An empty value removes the row.
	if ok, err := saveStep(resp, 1, "", later); err != nil || !ok {
		t.Fatalf("clear = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1`, resp); n != 0 {
		t.Errorf("%d step rows after clear, want 0", n)
	}

	// A done response takes no write.
	seed(t, e, `UPDATE pti_responses SET status = 'done' WHERE id = $1`, resp)
	if ok, err := saveStep(resp, 2, "late", later); err != nil || ok {
		t.Errorf("save on done = %v, %v, want false", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1`, resp); n != 0 {
		t.Errorf("a done response got a step row")
	}
}

func TestPGLiveSiteFormAndStarts(t *testing.T) {
	e := openPG(t)
	formID := seedLiveForm(t, e, "new-visit", true)
	seedLiveForm(t, e, "internal", false)
	f, err := liveSiteForm("new-visit")
	if err != nil || f == nil || f.Form != formID || f.FormVersion != 1 || len(f.Def.Steps) != 1 || f.Response != 0 {
		t.Fatalf("liveSiteForm = %+v, %v", f, err)
	}
	for _, slug := range []string{"internal", "unknown"} {
		if g, err := liveSiteForm(slug); g != nil || err != nil {
			t.Errorf("liveSiteForm(%q) = %v, %v", slug, g, err)
		}
	}

	if n, err := siteStartsLastHour(storeNow); err != nil || n != 0 {
		t.Fatalf("starts = %d, %v", n, err)
	}
	for _, age := range []time.Duration{10 * time.Minute, 50 * time.Minute, 2 * time.Hour} {
		_, resp, _ := newTokenDraft(t, formID, storeNow)
		seed(t, e, `UPDATE pti_responses SET created_at = $2::timestamptz WHERE id = $1`, resp, storeNow.Add(-age).Format(time.RFC3339))
	}
	if n, err := siteStartsLastHour(storeNow); err != nil || n != 2 {
		t.Errorf("starts = %d, %v, want 2", n, err)
	}
}

func TestPGSetPersonKeys(t *testing.T) {
	e := openPG(t)
	formID := seedLiveForm(t, e, "new-visit", true)
	_, _, person := newTokenDraft(t, formID, storeNow)
	if err := setPersonKeys(person, "jane@example.com", "ek", "bk"); err != nil {
		t.Fatal(err)
	}
	if err := setPersonKeys(person, "", "", "bk2"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_people WHERE id = $1 AND email = 'jane@example.com' AND email_key = 'ek' AND birth_key = 'bk2'`, person); n != 1 {
		t.Error("keys not as expected: empty values must keep what is there")
	}
}

// TestPGSaveStepKeepsLongerExpiry: a link that lives 14 days is not shortened
// by a saved step or a cleared one.
func TestPGSaveStepKeepsLongerExpiry(t *testing.T) {
	e := openPG(t)
	formID := seedLiveForm(t, e, "new-visit", true)
	tok, resp, _ := newTokenDraft(t, formID, storeNow)
	long := storeNow.Add(14 * 24 * time.Hour).Format(time.RFC3339)
	seed(t, e, `UPDATE pti_links SET expires_at = $2::timestamptz WHERE response = $1`, resp, long)
	seed(t, e, `UPDATE pti_responses SET draft_until = $2::timestamptz WHERE id = $1`, resp, long)
	for _, sealed := range []string{"sealed", ""} {
		if ok, err := saveStep(resp, 1, sealed, storeNow.Add(time.Hour)); err != nil || !ok {
			t.Fatalf("saveStep = %v, %v", ok, err)
		}
		if n := count(t, e, `SELECT count(*) FROM pti_links l JOIN pti_responses r ON r.id = l.response
 WHERE l.token_hash = $1 AND l.expires_at = $2::timestamptz AND r.draft_until = $2::timestamptz`, tokenHash(tok), long); n != 1 {
			t.Fatalf("expiry shortened (sealed %q)", sealed)
		}
	}
}
