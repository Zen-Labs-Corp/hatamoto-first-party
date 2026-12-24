package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const enrolKeys = `"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"`

// enrolCourseRow is the course price row of course "basics" with offer, for a
// viewer who is enrolled or not.
func enrolCourseRow(offer string, enrolled bool) string {
	e := "false"
	if enrolled {
		e = "true"
	}
	return `{"id":4,"entity_id":"c1","key":"basics","title":"Basics","open":true,"lessons":12,"previews":1,"offer":` + offer + `,"enrolled":` + e + `}`
}

const (
	freeOffer   = `{"id":7,"kind":"course","title":"Basics","courses":[4],"amount":0,"currency":"EUR","open":true}`
	paidOffer   = `{"id":7,"kind":"course","title":"Basics","courses":[4],"amount":8900,"currency":"EUR","open":true,"stripe_price_id":"price_1","price_amount":8900,"price_currency":"EUR"}`
	unsynced    = `{"id":7,"kind":"course","title":"Basics","courses":[4],"amount":8900,"currency":"EUR","open":true}`
	bundleOffer = `[{"id":9,"kind":"bundle","title":"All courses","courses":[4,5],"amount":15000,"currency":"EUR","open":true,"stripe_price_id":"price_2","price_amount":15000,"price_currency":"EUR"}]`
)

type enrolRig struct {
	h      *fakeHost
	cookie map[string]string
	row    string
	prices int
}

func newEnrolRig(t *testing.T, cfg, row string, signedIn bool) *enrolRig {
	t.Helper()
	h, m := site(t)
	h.settings = cfg
	h.kv[coursesOnKey] = "1"
	r := &enrolRig{h: h, row: row}
	h.entities = append(h.entities, map[string]any{"id": "c1", "path": "/courses/basics"})
	h.db[sqlCoursePrice] = func(a []any) (string, int64, error) {
		r.prices++
		if a[0] != "basics" && a[0] != "c1" {
			return "null", 0, nil
		}
		return r.row, 0, nil
	}
	h.db[sqlOfferByID] = func(a []any) (string, int64, error) {
		if argInt(a, 0) == 9 {
			return bundleOffer, 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlBundleLessons] = func([]any) (string, int64, error) { return `{"n":2,"lessons":20}`, 0, nil }
	if signedIn {
		m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0, LastActive: t0})
		raw, _, err := createSession(1)
		if err != nil {
			t.Fatal(err)
		}
		r.cookie = map[string]string{sessionCookie: raw}
	}
	return r
}

func (r *enrolRig) page(path string, q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: path, Query: q, Cookies: r.cookie, Blocks: []sdk.Block{{ID: "b1", Type: "hero"}}}
}

func (r *enrolRig) content(t *testing.T, q map[string]string) map[string]any {
	t.Helper()
	out, err := pageFilter(r.page("/enrol", q))
	if err != nil {
		t.Fatal(err)
	}
	return blockOf(t, out, enrolFormType).Content
}

func TestEnrolPageCoursesOff(t *testing.T) {
	for name, c := range map[string]struct {
		cfg  string
		want []string
	}{
		"off":  {`{"courses_enabled":"off"}`, []string{sdk.FnSettingsGet}},
		"auto": {`{}`, []string{sdk.FnSettingsGet, sdk.FnKVGet}},
	} {
		r := newEnrolRig(t, c.cfg, enrolCourseRow(freeOffer, false), false)
		delete(r.h.kv, coursesOnKey)
		r.h.calls = nil
		in := r.page("/enrol", map[string]string{"course": "basics"})
		out, err := pageFilter(in)
		if err != nil || !reflect.DeepEqual(out, in) {
			t.Errorf("%s: page changed: %+v %v", name, out, err)
		}
		if got := callNames(r.h); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: host calls %v, want %v", name, got, c.want)
		}
	}
}

func TestEnrolPageStates(t *testing.T) {
	cases := map[string]struct {
		cfg, row string
		want     map[string]any
		absent   []string
	}{
		"free": {`{"courses_enabled":"on"}`, enrolCourseRow(freeOffer, false),
			map[string]any{"can_enrol": true, "price": "Free", "button": "Enrol", "title": "Basics", "lessons": 12, "course_key": "basics", "newsletter": true, "ask_name": true},
			[]string{"paid", "waiver", "notice", "csrf", "email", "offer"}},
		"paid": {`{"courses_enabled":"on",` + enrolKeys + `,"stripe_tax":true}`, enrolCourseRow(paidOffer, false),
			map[string]any{"can_enrol": true, "paid": true, "price": "EUR 89", "button": "Pay with Stripe", "waiver": true, "tax_note": "VAT, worked out at checkout"},
			[]string{"notice"}},
		"paid, waiver off, no tax": {`{"courses_enabled":"on",` + enrolKeys + `,"eu_waiver":false}`, enrolCourseRow(paidOffer, false),
			map[string]any{"can_enrol": true, "paid": true, "waiver": false}, []string{"tax_note"}},
		"soon: no price": {`{"courses_enabled":"on",` + enrolKeys + `}`, enrolCourseRow(unsynced, false),
			map[string]any{"price": "EUR 89", "notice": "Enrolment opens soon."}, []string{"can_enrol"}},
		"soon: no keys": {`{"courses_enabled":"on"}`, enrolCourseRow(paidOffer, false),
			map[string]any{"notice": "Enrolment opens soon."}, []string{"can_enrol"}},
		"closed": {`{"courses_enabled":"on"}`, strings.Replace(enrolCourseRow(freeOffer, false), `"open":true,"lessons"`, `"open":false,"lessons"`, 1),
			map[string]any{"notice": "This course is not open for enrolment."}, []string{"can_enrol"}},
		"no offer": {`{"courses_enabled":"on"}`, enrolCourseRow("null", false),
			map[string]any{"notice": "This course is not open for enrolment."}, []string{"can_enrol"}},
		"enrolled": {`{"courses_enabled":"on"}`, enrolCourseRow(freeOffer, true),
			map[string]any{"notice": "You're already enrolled.", "back": "/courses/basics"}, []string{"can_enrol"}},
	}
	for name, c := range cases {
		r := newEnrolRig(t, c.cfg, c.row, strings.HasPrefix(name, "enrolled"))
		got := r.content(t, map[string]string{"course": "basics"})
		for k, w := range c.want {
			if got[k] != w {
				t.Errorf("%s: %s = %v, want %v", name, k, got[k], w)
			}
		}
		for _, k := range c.absent {
			if _, has := got[k]; has {
				t.Errorf("%s: unexpected key %s", name, k)
			}
		}
		// A signed-in viewer costs the session lookup on top.
		if n := len(r.h.dbCalls()); n > 2+len(r.cookie) {
			t.Errorf("%s: %d queries", name, n)
		}
	}
}

func TestEnrolPageSignedInAndOut(t *testing.T) {
	cfg := `{"courses_enabled":"on"}`
	out := newEnrolRig(t, cfg, enrolCourseRow(freeOffer, false), false).content(t, map[string]string{"course": "basics"})
	if out["csrf"] != nil || out["email"] != nil || out["newsletter"] != true || out["ask_name"] != true {
		t.Errorf("signed out: %v", out)
	}
	r := newEnrolRig(t, cfg, enrolCourseRow(freeOffer, false), true)
	in := r.content(t, map[string]string{"course": "basics"})
	sess, _ := lookupSession(r.cookie[sessionCookie])
	if in["csrf"] != sess.CSRF || in["email"] != "ada@example.com" || in["newsletter"] != nil || in["ask_name"] != nil {
		t.Errorf("signed in: %v", in)
	}
}

func TestEnrolPageUnknownAndForeignOffers(t *testing.T) {
	cfg := `{"courses_enabled":"on"}`
	for name, q := range map[string]map[string]string{
		"unknown course":      {"course": "nope"},
		"offer of another":    {"course": "basics", "offer": "99"},
		"unknown offer":       {"offer": "99"},
		"course offer by id":  {"offer": "7"},
		"bad offer":           {"offer": "x"},
		"nothing":             {},
		"very long course":    {"course": strings.Repeat("a", 200)},
		"zero offer":          {"offer": "0"},
		"negative offer":      {"offer": "-3"},
		"offer, other course": {"course": "nope", "offer": "7"},
	} {
		r := newEnrolRig(t, cfg, enrolCourseRow(freeOffer, false), false)
		got := r.content(t, q)
		if got["notice"] != "This course is not available." || got["can_enrol"] != nil {
			t.Errorf("%s: %v", name, got)
		}
	}
	// A matching offer id with the course is fine.
	r := newEnrolRig(t, cfg, enrolCourseRow(freeOffer, false), false)
	if got := r.content(t, map[string]string{"course": "basics", "offer": "7"}); got["can_enrol"] != true {
		t.Errorf("matching offer: %v", got)
	}
}

func TestEnrolPageBundle(t *testing.T) {
	r := newEnrolRig(t, `{"courses_enabled":"on",`+enrolKeys+`}`, "null", false)
	got := r.content(t, map[string]string{"offer": "9"})
	want := map[string]any{"title": "All courses", "lessons": 20, "offer": "9", "can_enrol": true, "paid": true, "price": "EUR 150", "course_key": ""}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %v, want %v", k, got[k], w)
		}
	}
	if r.prices != 0 || len(r.h.dbCalls()) != 2 {
		t.Errorf("queries: %d prices, %d calls", r.prices, len(r.h.dbCalls()))
	}
	// A bundle with a course that is not published is not for sale.
	r.h.db[sqlBundleLessons] = func([]any) (string, int64, error) { return `{"n":1,"lessons":5}`, 0, nil }
	if got := r.content(t, map[string]string{"offer": "9"}); got["notice"] != "This course is not available." {
		t.Errorf("unpublished course: %v", got)
	}
}

func TestEnrolPageFailsOpen(t *testing.T) {
	r := newEnrolRig(t, `{"courses_enabled":"on"}`, enrolCourseRow(freeOffer, false), false)
	r.h.db[sqlCoursePrice] = func([]any) (string, int64, error) { panic("boom") }
	in := r.page("/enrol", map[string]string{"course": "basics"})
	if out, err := pageFilter(in); err != nil || !reflect.DeepEqual(out, in) {
		t.Errorf("panic: %+v %v", out, err)
	}
	r.h.db[sqlCoursePrice] = func([]any) (string, int64, error) { return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable} }
	if out, err := pageFilter(in); err != nil || !reflect.DeepEqual(out, in) {
		t.Errorf("db error: %+v %v", out, err)
	}
}

func TestEnrolPageOnlyExactPath(t *testing.T) {
	h := newFakeHost(t)
	for _, path := range []string{"/enrolx", "/enrol/a", "/enrol/"} {
		in := pageAt(path, map[string]string{"course": "basics"}, map[string]string{"s": newToken()})
		if out, err := pageFilter(in); err != nil || !reflect.DeepEqual(out, in) {
			t.Errorf("%s: changed the page: %+v %v", path, out, err)
		}
	}
	if len(h.calls) != 0 {
		t.Fatalf("host calls: %v", h.calls)
	}
}

func coursePageRig(t *testing.T, row string, signedIn bool) *enrolRig {
	r := newEnrolRig(t, `{"courses_enabled":"on"}`, row, signedIn)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		return jsonInto(mustJSON(map[string]any{"items": learnLessons(), "next_cursor": nil}), out)
	}
	t.Cleanup(func() { callHost = inner })
	r.h.db[sqlCourseViewer] = func([]any) (string, int64, error) { return `{"enrolled":false,"done":[]}`, 0, nil }
	return r
}

func blockIDs(p sdk.PageContext) string {
	var s []string
	for _, b := range p.Blocks {
		s = append(s, b.ID+":"+b.Type)
	}
	return strings.Join(s, ",")
}

func TestCoursePagePriceCard(t *testing.T) {
	r := coursePageRig(t, enrolCourseRow(paidOffer, false), false)
	out, err := pageFilter(learnPage("/courses/c1", "course", "c1", nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := blockIDs(out); got != "b1:hero,members-course:members_course_outline,members-course-enrol:members_course_enrol" {
		t.Fatalf("blocks %s", got)
	}
	card := blockOf(t, out, enrolType).Content
	if card["course_key"] != "basics" || card["price"] != "EUR 89" || card["lessons"] != 12 || card["can_enrol"] != nil || card["notice"] != "Enrolment opens soon." {
		t.Errorf("card %v", card)
	}
	// Ready to sell: the link shows.
	r.h.settings = `{"courses_enabled":"on",` + enrolKeys + `}`
	out, _ = pageFilter(learnPage("/courses/c1", "course", "c1", nil))
	if card := blockOf(t, out, enrolType).Content; card["can_enrol"] != true || card["notice"] != nil {
		t.Errorf("ready card %v", card)
	}
	// Lesson pages get no card and no price query.
	n := r.prices
	out, _ = pageFilter(learnPage("/courses/c1/a2", "lesson", "a2", nil))
	if r.prices != n || strings.Contains(blockIDs(out), enrolType) {
		t.Errorf("lesson page: %s, %d price queries", blockIDs(out), r.prices-n)
	}
}

func TestCoursePagePriceCardFillsExistingBlock(t *testing.T) {
	coursePageRig(t, enrolCourseRow(freeOffer, false), false)
	in := learnPage("/courses/c1", "course", "c1", nil)
	in.Blocks = []sdk.Block{{ID: "b1", Type: "hero"}, {ID: "e", Type: enrolType, Title: "Join", Content: map[string]any{"old": 1}}, {ID: "f", Type: "footer"}}
	out, _ := pageFilter(in)
	if got := blockIDs(out); got != "b1:hero,members-course:members_course_outline,e:members_course_enrol,f:footer" {
		t.Fatalf("blocks %s", got)
	}
	b := blockOf(t, out, enrolType)
	if b.Title != "Join" || b.Content["old"] != nil || b.Content["price"] != "Free" || b.Content["can_enrol"] != true {
		t.Errorf("filled block %+v", b)
	}
}

func TestCoursePagePriceCardAbsent(t *testing.T) {
	for name, row := range map[string]string{
		"enrolled":  enrolCourseRow(freeOffer, true),
		"no offer":  enrolCourseRow("null", false),
		"closed":    strings.Replace(enrolCourseRow(freeOffer, false), `"open":true,"lessons"`, `"open":false,"lessons"`, 1),
		"no course": "null",
	} {
		coursePageRig(t, row, false)
		out, _ := pageFilter(learnPage("/courses/c1", "course", "c1", nil))
		if strings.Contains(blockIDs(out), enrolType) {
			t.Errorf("%s: card placed: %s", name, blockIDs(out))
		}
	}
}

func TestPlaceEnrolCard(t *testing.T) {
	card := map[string]any{"price": "Free"}
	in := sdk.PageContext{Blocks: []sdk.Block{{ID: "h", Type: "hero"}, {ID: "o", Type: outlineType}, {ID: "f", Type: "footer"}}}
	if got := blockIDs(placeEnrolCard(in, card)); got != "h:hero,o:members_course_outline,members-course-enrol:members_course_enrol,f:footer" {
		t.Errorf("after outline: %s", got)
	}
	in = sdk.PageContext{Blocks: []sdk.Block{{ID: "h", Type: "hero"}}}
	if got := blockIDs(placeEnrolCard(in, card)); got != "h:hero,members-course-enrol:members_course_enrol" || len(in.Blocks) != 1 {
		t.Errorf("append: %s", got)
	}
}

func TestEnrolSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlBundleLessons)
}

func confirmPage() sdk.PageContext {
	in := learnPage("/courses/c1", "course", "c1", nil)
	in.Query = map[string]string{"from": "enrol"}
	return in
}

func TestCoursePageEnrolConfirmation(t *testing.T) {
	r := coursePageRig(t, enrolCourseRow(freeOffer, true), true)
	r.h.db[sqlCourseViewer] = func([]any) (string, int64, error) { return `{"enrolled":true,"done":[]}`, 0, nil }
	in := confirmPage()
	in.Cookies = r.cookie
	out, _ := pageFilter(in)
	card := blockOf(t, out, enrolType).Content
	if card["enrolled"] != true || card["title"] != "Basics" || card["start_label"] != "Start lesson 1" || card["start_url"] != "/courses/c1/a1" {
		t.Errorf("card %v", card)
	}
	// Without the flag the enrolled viewer gets no card.
	in.Query = nil
	if out, _ := pageFilter(in); strings.Contains(blockIDs(out), enrolType) {
		t.Errorf("card without flag: %s", blockIDs(out))
	}
}

func TestCoursePageEnrolConfirmationWithoutOutline(t *testing.T) {
	r := coursePageRig(t, enrolCourseRow(freeOffer, true), true)
	r.h.db[sqlCourseViewer] = func([]any) (string, int64, error) { return "", 0, errors.New("down") }
	in := confirmPage()
	in.Cookies = r.cookie
	out, _ := pageFilter(in)
	card := blockOf(t, out, enrolType).Content
	if card["start_url"] != "/courses/c1" || card["start_label"] != "Go to the course" {
		t.Errorf("card %v", card)
	}
}

func TestCoursePageNotEnrolledWithFlagKeepsPriceCard(t *testing.T) {
	coursePageRig(t, enrolCourseRow(freeOffer, false), false)
	out, _ := pageFilter(confirmPage())
	if card := blockOf(t, out, enrolType).Content; card["can_enrol"] != true || card["enrolled"] != nil {
		t.Errorf("card %v", card)
	}
}
