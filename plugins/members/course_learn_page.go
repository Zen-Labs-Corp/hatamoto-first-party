package main

import (
	"fmt"

	"hatamoto.dev/sdk"
)

const (
	outlineType   = "members_course_outline"
	playerType    = "members_course_player"
	enrolType     = "members_course_enrol"
	courseBlockID = "members-course"
)

// coursePage builds the block of a course or lesson page: the outline of a
// course, the player of a lesson. ok is false when the page stays as it was:
// another kind of entry, an unreadable list, a lesson that is not in its
// course's list, or a course with nothing to show. It reads one lesson list
// and runs at most one query.
func coursePage(p sdk.PageContext, sess *session) (typ string, content map[string]any, ok bool) {
	if p.Entity == nil || (p.Entity.SchemaSlug != courseSchema && p.Entity.SchemaSlug != lessonSchema) {
		return "", nil, false
	}
	lessons, err := courseLessons()
	if err != nil {
		logWarn("courses: outline " + hostCode(err))
		return "", nil, false
	}
	courseID, currentID := p.Entity.ID, ""
	if p.Entity.SchemaSlug == lessonSchema {
		courseID, currentID = "", p.Entity.ID
		for _, l := range lessons {
			if l.ID == currentID {
				courseID = l.ParentID
			}
		}
		if courseID == "" {
			return "", nil, false
		}
	}
	v, err := courseViewer(sess, courseID)
	if err != nil {
		logWarn("courses: viewer " + hostCode(err))
		return "", nil, false
	}
	o := buildOutline(lessons, courseID, v, currentID)
	if len(o.Items) == 0 {
		return "", nil, false
	}
	content = map[string]any{"modules": o.moduleMaps()}
	if v.Enrolled {
		content["progress"] = progressText(o.DoneCount, len(o.Items))
	}
	if currentID == "" {
		return outlineType, content, true
	}
	if o.Cur < 0 {
		return "", nil, false
	}
	cur := o.Items[o.Cur]
	content["position"] = fmt.Sprintf("%d / %d", o.Cur+1, len(o.Items))
	content["lesson"] = cur.ID
	content["can_complete"] = v.Enrolled
	if v.Enrolled {
		content["done"] = cur.Done
		content["csrf"] = sess.CSRF
	}
	prev, next, okPrev, okNext := o.prevNext()
	if okPrev {
		content["prev"], content["prev_title"] = prev.URL, prev.Title
	}
	if okNext {
		content["next"], content["next_title"] = next.URL, next.Title
	}
	return playerType, content, true
}

// placeCourseBlock puts the course block on the page: it fills a block of its
// own type, else goes in before a members_course_enrol block (which is left as
// it is), else fills a block anchored "members", else is appended. p is not
// changed.
func placeCourseBlock(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	fill := func(i int) sdk.PageContext {
		blocks[i] = sdk.Block{ID: blocks[i].ID, Type: typ, Title: blocks[i].Title, Content: content}
		p.Blocks = blocks
		return p
	}
	for i, b := range blocks {
		if b.Type == typ {
			return fill(i)
		}
	}
	for i, b := range blocks {
		if b.Type == enrolType {
			blocks = append(blocks[:i], append([]sdk.Block{{ID: courseBlockID, Type: typ, Content: content}}, blocks[i:]...)...)
			p.Blocks = blocks
			return p
		}
	}
	for i, b := range blocks {
		if b.Fields["anchor"] == placeholderAnchor {
			return fill(i)
		}
	}
	p.Blocks = append(blocks, sdk.Block{ID: courseBlockID, Type: typ, Content: content})
	return p
}

// coursePageFilter fills a course or lesson page. While courses are off it
// returns after the settings read (and the flag read in auto mode). A signed-out
// visitor still gets the outline. It never fails a render.
func coursePageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	out = p
	defer func() {
		if recover() != nil {
			out, err = p, nil
		}
	}()
	cfg, err := loadSettings()
	if err != nil {
		return p, nil
	}
	if !cfg.signInEnabled() {
		return p, nil
	}
	if on, err := courseOn(cfg); err != nil || !on {
		return p, nil
	}
	if p.Entity == nil || (p.Entity.SchemaSlug != courseSchema && p.Entity.SchemaSlug != lessonSchema) {
		return p, nil
	}
	sess, cookies, ok := currentSession(p.Cookies[sessionCookie])
	if !ok {
		return p, nil
	}
	start := ""
	if typ, content, ok := coursePage(p, sess); ok {
		out = placeCourseBlock(p, typ, content)
		if typ == outlineType {
			start = firstLessonURL(content)
		}
	}
	if p.Entity.SchemaSlug == courseSchema {
		if card, ok := enrolCard(p.Entity.ID, sess, cfg, p.Query["from"] == "enrol", start, p.Path); ok {
			out = placeEnrolCard(out, card)
		}
	}
	out.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cookies...)
	return out, nil
}

// firstLessonURL is the URL of the first lesson of an outline content, "" when
// there is none.
func firstLessonURL(content map[string]any) string {
	mods, _ := content["modules"].([]map[string]any)
	if len(mods) == 0 {
		return ""
	}
	lessons, _ := mods[0]["lessons"].([]map[string]any)
	if len(lessons) == 0 {
		return ""
	}
	url, _ := lessons[0]["url"].(string)
	return url
}
