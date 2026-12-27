package main

import (
	"maps"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

const (
	pathHome          = "/"
	pathSchedule      = "/schedule"
	mainBlockID       = "class-booking-main"
	placeholderAnchor = "class-booking"
	typeSchedule      = "class_schedule"
	typeToday         = "class_today"
)

// pageFilter fills the live schedule on /schedule and the today strip (and
// the schedule, when the page has one) on the home page. Every other path
// returns at once, and so does the home page without a block for it: the
// hook runs on every public page view. It never fails a render: a panic
// leaves the page as it was, and so does a host error, which is logged but not
// returned: these pages are never cached, and an error would only count as a
// degraded render in the host. The home page never gets a block it did not ask
// for.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if recover() != nil {
			out, err = p, nil
		}
	}()
	switch p.Path {
	case pathSchedule:
	case pathHome:
		if !hasBlock(p, typeToday, typeSchedule) {
			return p, nil
		}
	case pathBook, pathSignin, pathAccount:
		return bookPageFilter(p), nil
	case pathDayPass:
		return dayPassFilter(p), nil
	case pathRooms:
		return roomsPageFilter(p), nil
	case pathRegister:
		return registerPageFilter(p), nil
	case pathPricing, pathNewHere:
		return pricingPageFilter(p), nil
	default:
		return p, nil
	}
	s, err := loadSettings()
	if err != nil {
		logStep("page settings", err)
		return p, nil
	}
	nowT := now().In(s.Loc)
	today := time.Date(nowT.Year(), nowT.Month(), nowT.Day(), 0, 0, 0, 0, s.Loc)
	var q scheduleQuery
	if p.Path == pathSchedule {
		q = parseScheduleQuery(p.Query, today, maxWeek)
	}
	start := windowStart(today, q.Week)
	rows, latest, err := loadWindow(start, start.AddDate(0, 0, 7))
	if err != nil {
		logStep("page sessions", err)
		return p, nil
	}
	last := s.pagedWeek(latest, today)
	if p.Path == pathSchedule {
		// The window is read before the last page is known; a week or day
		// past it falls back to this week, which costs a second read only then.
		q2 := parseScheduleQuery(p.Query, today, last)
		if q2.Week != q.Week {
			start = windowStart(today, q2.Week)
			if rows, _, err = loadWindow(start, start.AddDate(0, 0, 7)); err != nil {
				logStep("page sessions", err)
				return p, nil
			}
		}
		q = q2
	}
	content := map[string]map[string]any{typeSchedule: buildSchedule(rows, q, s, last, today, nowT)}
	if p.Path == pathHome {
		content[typeToday] = buildToday(rows, s, nowT)
	}
	return fillBlocks(p, content, p.Path == pathSchedule), nil
}

// hasBlock reports a block of one of the types, or the placeholder anchor.
func hasBlock(p sdk.PageContext, types ...string) bool {
	for _, b := range p.Blocks {
		if b.Fields["anchor"] == placeholderAnchor {
			return true
		}
		for _, t := range types {
			if b.Type == t {
				return true
			}
		}
	}
	return false
}

// titledVariant is the class_schedule block variant that keeps the section
// heading on /schedule.
const titledVariant = "titled"

// scheduleContent drops the section heading on /schedule, where the page
// titles it, unless the block asks for it. It never changes c.
func scheduleContent(c map[string]any, b sdk.Block, onSchedule bool) map[string]any {
	if !onSchedule || b.Fields["variant"] == titledVariant {
		return c
	}
	out := maps.Clone(c)
	delete(out, "title")
	return out
}

// fillBlocks gives the content to the blocks of each type in content, and the
// schedule to a placeholder anchor block, keeping id and title. When nothing
// was filled and appendIfMissing (the /schedule page) is set it appends one
// schedule block. On /schedule the schedule has no heading unless the block's
// variant is "titled". p is not changed.
func fillBlocks(p sdk.PageContext, content map[string]map[string]any, appendIfMissing bool) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	filled := false
	for i, b := range blocks {
		typ := b.Type
		if typ != typeToday && typ != typeSchedule {
			if b.Fields["anchor"] != placeholderAnchor {
				continue
			}
			typ = typeSchedule
		}
		c, ok := content[typ]
		if !ok {
			continue
		}
		if typ == typeSchedule {
			c = scheduleContent(c, b, appendIfMissing)
		}
		blocks[i] = sdk.Block{ID: b.ID, Type: typ, Title: b.Title, Content: c}
		filled = true
	}
	if !filled && appendIfMissing {
		blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: typeSchedule, Content: scheduleContent(content[typeSchedule], sdk.Block{}, true)})
	}
	p.Blocks = blocks
	return p
}
