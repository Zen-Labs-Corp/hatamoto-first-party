package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

const (
	// outlinePages x lessonListLimit is the most published lessons one view reads.
	outlinePages = 8
	// coursePrefix is the path prefix of course and lesson pages.
	coursePrefix = "/courses/"

	classItem = "hm-crs-outline__item"
)

// viewer is what the outline needs to know about whoever looks at the page.
type viewer struct {
	Active   bool // a signed-in active member
	Enrolled bool
	Done     map[string]bool
}

type outlineItem struct {
	ID, Title, URL, Module         string
	Minutes, N                     int
	Preview, Locked, Done, Current bool
}

type outlineModule struct {
	Title string
	Items []outlineItem
}

// outline is the ordered lessons of one course. Items is the flat order,
// grouped by module; Cur indexes the current lesson, -1 when there is none.
type outline struct {
	Items     []outlineItem
	Modules   []outlineModule
	Cur       int
	DoneCount int
}

// courseLessons reads every published lesson of the site. A list that does
// not fit outlinePages is an error: the caller leaves the page unchanged
// rather than show a partial outline.
func courseLessons() ([]listedEntity, error) {
	lessons, truncated, err := listPublished(lessonSchema, lessonListLimit, outlinePages)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, errors.New("too many lessons")
	}
	return lessons, nil
}

// locked reports whether the viewer cannot read a lesson with these
// attributes. Access is read like accessOf does: a string or an object, and a
// value that is not understood counts as gated. A members lesson is open to
// any active member; every other gate needs an enrolment (a paid subscriber
// who is not enrolled still sees it locked).
func locked(attrs map[string]any, v viewer) bool {
	raw, err := json.Marshal(attrs["access"])
	if err != nil {
		return !v.Enrolled
	}
	switch level, _ := accessOf(raw); level {
	case "public":
		return false
	case "members":
		return !v.Active && !v.Enrolled
	}
	return !v.Enrolled
}

// buildOutline keeps the lessons whose parent is courseID, orders them by
// (sort_order, published_at, id), groups them by module in order of first
// appearance and numbers them 1..N.
func buildOutline(lessons []listedEntity, courseID string, v viewer, currentID string) outline {
	var mine []listedEntity
	for _, l := range lessons {
		if l.ParentID == courseID && pathOrEmpty(l.Path) != "" {
			mine = append(mine, l)
		}
	}
	sort.SliceStable(mine, func(i, j int) bool {
		a, b := mine[i], mine[j]
		if a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		if a.PublishedAt != b.PublishedAt {
			return a.PublishedAt < b.PublishedAt
		}
		return a.ID < b.ID
	})
	o := outline{Cur: -1}
	at := map[string]int{}
	for _, l := range mine {
		module, _ := l.Attributes["module"].(string)
		module = oneLine(module)
		it := outlineItem{ID: l.ID, Title: oneLine(l.Name), URL: pathOrEmpty(l.Path), Module: module}
		if it.Title == "" {
			it.Title = l.Slug
		}
		it.Preview, _ = l.Attributes["preview"].(bool)
		if m, ok := l.Attributes["duration_minutes"].(float64); ok && m > 0 {
			it.Minutes = int(m)
		}
		it.Locked = locked(l.Attributes, v)
		it.Done = v.Enrolled && v.Done[l.ID]
		it.Current = l.ID == currentID
		i, ok := at[module]
		if !ok {
			i = len(o.Modules)
			at[module] = i
			o.Modules = append(o.Modules, outlineModule{Title: module})
		}
		o.Modules[i].Items = append(o.Modules[i].Items, it)
	}
	for mi := range o.Modules {
		for ii := range o.Modules[mi].Items {
			it := &o.Modules[mi].Items[ii]
			it.N = len(o.Items) + 1
			if it.Current {
				o.Cur = len(o.Items)
			}
			if it.Done {
				o.DoneCount++
			}
			o.Items = append(o.Items, *it)
		}
	}
	return o
}

// prevNext are the lessons around the current one.
func (o outline) prevNext() (prev, next outlineItem, okPrev, okNext bool) {
	if o.Cur < 0 {
		return
	}
	if o.Cur > 0 {
		prev, okPrev = o.Items[o.Cur-1], true
	}
	if o.Cur+1 < len(o.Items) {
		next, okNext = o.Items[o.Cur+1], true
	}
	return
}

// itemClass is built here because a template may not branch inside a tag.
func itemClass(it outlineItem) string {
	var b strings.Builder
	b.WriteString(classItem)
	for _, m := range []struct {
		on   bool
		name string
	}{{it.Done, "done"}, {it.Current, "current"}, {it.Locked, "locked"}, {it.Preview, "preview"}} {
		if m.on {
			b.WriteString(" " + classItem + "--" + m.name)
		}
	}
	return b.String()
}

func itemState(it outlineItem) string {
	switch {
	case it.Done:
		return "Done"
	case it.Locked:
		return "Locked"
	case it.Preview:
		return "Free preview"
	}
	return ""
}

// moduleMaps is the outline as section content.
func (o outline) moduleMaps() []map[string]any {
	mods := make([]map[string]any, 0, len(o.Modules))
	for _, m := range o.Modules {
		lessons := make([]map[string]any, 0, len(m.Items))
		for _, it := range m.Items {
			minutes := ""
			if it.Minutes > 0 {
				minutes = fmt.Sprintf("%d min", it.Minutes)
			}
			lessons = append(lessons, map[string]any{
				"n": it.N, "title": it.Title, "url": it.URL, "minutes": minutes,
				"state": itemState(it), "class": itemClass(it), "current": it.Current,
			})
		}
		mods = append(mods, map[string]any{"title": m.Title, "lessons": lessons})
	}
	return mods
}
