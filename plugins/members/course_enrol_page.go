package main

import (
	"encoding/json"
	"strconv"

	"hatamoto.dev/sdk"
)

const (
	enrolFormType    = "members_course_enrol_form"
	enrolCardBlockID = "members-course-enrol"
	maxEnrolKey      = 100

	noticeSoon        = "Enrolment opens soon."
	noticeClosed      = "This course is not open for enrolment."
	noticeEnrolled    = "You're already enrolled."
	noticeUnavailable = "This course is not available."
)

// sqlBundleLessons counts the published courses of a bundle and their
// lessons; the argument is the offer's course ids as a JSON array.
const sqlBundleLessons = `SELECT jsonb_build_object('n', count(*), 'lessons', coalesce(sum(lessons), 0)) FROM course_map ` +
	`WHERE published AND id IN (SELECT x::bigint FROM jsonb_array_elements_text($1::jsonb) x)`

// coursePath is the public path of a course entry, "/account" on any error.
func coursePath(entityID string) string {
	var e struct {
		Path string `json:"path"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]string{"id": entityID}, &e); err != nil {
		return pathAccount
	}
	if p := pathOrEmpty(e.Path); p != "" {
		return p
	}
	return pathAccount
}

func signedIn(sess *session) bool { return sess != nil && sess.Status == "active" }

// enrolPage fills /enrol?course=<key> or ?offer=<id>. It reads the settings
// (and the flag in auto mode), then at most two queries: the course with its
// offer, or a bundle offer and its lessons. It never calls Stripe, and any
// error leaves the page as it was.
func enrolPage(p sdk.PageContext, sess *session) (out sdk.PageContext) {
	out = p
	defer func() {
		if recover() != nil {
			out = p
		}
	}()
	cfg, err := loadSettings()
	if err != nil {
		return p
	}
	if on, err := courseOn(cfg); err != nil || !on {
		return p
	}
	var memberID int64
	if signedIn(sess) {
		memberID = sess.MemberID
	}
	c, ok, err := enrolTarget(p.Query["course"], p.Query["offer"], memberID)
	if err != nil {
		logWarn("courses: enrol page " + hostCode(err))
		return p
	}
	if !ok {
		return placeBlock(p, enrolFormType, map[string]any{"notice": noticeUnavailable})
	}
	return placeBlock(p, enrolFormType, enrolFormContent(cfg, c, c.Offer, sess))
}

// enrolTarget resolves the query to what is for sale: a course with its open
// offer, or a bundle (a coursePrice with no key, titled like the offer). ok is
// false for an unknown course or offer, an offer of another course, or a
// closed offer. A bundle is never marked enrolled here: the order checks it.
func enrolTarget(key, offerParam string, memberID int64) (c *coursePrice, ok bool, err error) {
	var offerID int64
	if offerParam != "" {
		if offerID, _ = strconv.ParseInt(offerParam, 10, 64); offerID <= 0 {
			return nil, false, nil
		}
	}
	if key != "" {
		if len(key) > maxEnrolKey {
			return nil, false, nil
		}
		c, err = loadCoursePrice(key, memberID)
		if err != nil || c == nil {
			return nil, false, err
		}
		if offerID != 0 && (c.Offer == nil || c.Offer.ID != offerID) {
			return nil, false, nil
		}
		return c, true, nil
	}
	if offerID == 0 {
		return nil, false, nil
	}
	o, err := offerByID(offerID)
	if err != nil || o == nil || o.Kind != "bundle" || !o.Open {
		return nil, false, err
	}
	var sum struct {
		N       int `json:"n"`
		Lessons int `json:"lessons"`
	}
	ids, _ := json.Marshal(o.Courses)
	if err := dbJSON(sqlBundleLessons, &sum, string(ids)); err != nil {
		return nil, false, err
	}
	if sum.N != len(o.Courses) {
		return nil, false, nil
	}
	return &coursePrice{Title: o.Title, Open: true, Lessons: sum.Lessons, Offer: o}, true, nil
}

// enrolFormContent is the content of the enrol form section; Go builds every
// string the template shows. o is the offer being bought (c.Offer).
func enrolFormContent(cfg settings, c *coursePrice, o *offer, sess *session) map[string]any {
	content := map[string]any{"title": c.Title, "lessons": c.Lessons, "course_key": c.Key}
	if o != nil && o.Kind == "bundle" {
		content["offer"] = strconv.FormatInt(o.ID, 10)
	}
	if signedIn(sess) {
		content["email"], content["csrf"] = sess.Email, sess.CSRF
	} else {
		content["newsletter"], content["ask_name"] = true, true
	}
	switch enrolState(c, cfg) {
	case "free":
		content["can_enrol"], content["price"], content["button"] = true, "Free", "Enrol"
	case "paid":
		content["can_enrol"], content["paid"], content["price"], content["button"] = true, true, priceText(o), "Pay with Stripe"
		content["waiver"] = cfg.euWaiver()
		if cfg.StripeTax {
			content["tax_note"] = "VAT, worked out at checkout"
		}
	case "soon":
		content["price"], content["notice"] = priceText(o), noticeSoon
	case "enrolled":
		content["notice"], content["back"] = noticeEnrolled, coursePath(c.EntityID)
	default:
		content["notice"] = noticeClosed
	}
	return content
}

// enrolCard is the price card of a course page: false when the course has no
// offer or it is closed, or the viewer is enrolled (who gets a confirmation
// card, with a link to start, only right after enrolling: confirm). It runs
// one query.
func enrolCard(entityID string, sess *session, cfg settings, confirm bool, start, page string) (map[string]any, bool) {
	var memberID int64
	if signedIn(sess) {
		memberID = sess.MemberID
	}
	c, err := loadCoursePrice(entityID, memberID)
	if err != nil {
		logWarn("courses: price " + hostCode(err))
		return nil, false
	}
	if c == nil {
		return nil, false
	}
	if confirm && signedIn(sess) && enrolState(c, cfg) == "enrolled" {
		card := map[string]any{"enrolled": true, "title": oneLine(c.Title), "start_url": start, "start_label": "Start lesson 1"}
		if start == "" {
			card["start_url"], card["start_label"] = page, "Go to the course"
		}
		return card, true
	}
	card := map[string]any{"course_key": c.Key, "price": priceText(c.Offer), "lessons": c.Lessons}
	switch enrolState(c, cfg) {
	case "free", "paid":
		card["can_enrol"] = true
	case "soon":
		card["notice"] = noticeSoon
	default:
		return nil, false
	}
	return card, true
}

// placeEnrolCard puts the price card on a course page: it fills a block of
// its own type, else goes in after the outline block, else is appended. p is
// not changed.
func placeEnrolCard(p sdk.PageContext, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	for i, b := range blocks {
		if b.Type == enrolType {
			blocks[i] = sdk.Block{ID: b.ID, Type: enrolType, Title: b.Title, Content: content}
			p.Blocks = blocks
			return p
		}
	}
	card := sdk.Block{ID: enrolCardBlockID, Type: enrolType, Content: content}
	for i, b := range blocks {
		if b.Type == outlineType || b.ID == courseBlockID {
			p.Blocks = append(blocks[:i+1], append([]sdk.Block{card}, blocks[i+1:]...)...)
			return p
		}
	}
	p.Blocks = append(blocks, card)
	return p
}
