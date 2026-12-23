package main

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The menu and the team grid read their entries through a snapshot of the
// published entries and the plugin's own rows, because a plugin template can
// call only the plugin's funcs. One snapshot per wasm instance, rebuilt by the
// first call after catalogTTL.
const catalogTTL = 15 * time.Second

// catalogNow is the snapshot clock; tests move it.
var catalogNow = time.Now

// menuItem is one published service with its display text already worked out.
type menuItem struct {
	ID, Slug, Path, Name, Category string
	Price, Time, Meta              string
	Bookable                       bool // the row exists, is active and bookable online
}

// teamItem is one published team member.
type teamItem struct {
	ID, Slug, Path, Name, Role, Specs, Days, Photo string
	Bookable                                       bool // the staff row is active and bookable
	Video                                          bool // the entry says offers_video
}

type staffRef struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

var (
	menuSnap []menuItem
	menuAt   time.Time
	menuOK   bool
	teamSnap []teamItem
	teamAt   time.Time
	teamOK   bool
)

// invalidateCatalog drops both snapshots (this instance only).
func invalidateCatalog() { menuOK, teamOK = false, false }

// currentMenu returns the snapshot, rebuilding it after catalogTTL. A host
// error gives nil and is not cached, so the next call retries.
func currentMenu() []menuItem {
	if menuOK && catalogNow().Sub(menuAt) < catalogTTL {
		return menuSnap
	}
	items, err := loadMenu()
	if err != nil {
		return nil
	}
	menuSnap, menuAt, menuOK = items, catalogNow(), true
	return menuSnap
}

// currentTeam is currentMenu for the team.
func currentTeam() []teamItem {
	if teamOK && catalogNow().Sub(teamAt) < catalogTTL {
		return teamSnap
	}
	items, err := loadTeam()
	if err != nil {
		return nil
	}
	teamSnap, teamAt, teamOK = items, catalogNow(), true
	return teamSnap
}

const allPriceFactsSQL = `SELECT coalesce(jsonb_object_agg(f.service_id, f.facts), '{}'::jsonb) FROM (
  SELECT s.service_id, jsonb_build_object('active', s.active, 'bookable', s.bookable_online, 'from', s.price_from_cents,
    'lo', min(coalesce(x.price_cents, s.price_from_cents)), 'hi', max(coalesce(x.price_cents, s.price_from_cents))) AS facts
  FROM sbk_services s
  LEFT JOIN (SELECT ss.service_id, ss.price_cents FROM sbk_staff_services ss
    JOIN sbk_staff st ON st.id = ss.staff_id AND st.active AND st.bookable) x ON x.service_id = s.service_id
  GROUP BY s.service_id) f`

const allStaffLinesSQL = `SELECT coalesce(jsonb_object_agg(x.service_id, x.staff), '{}'::jsonb) FROM (
  SELECT ss.service_id, jsonb_agg(jsonb_build_object('name', st.name, 'role', st.role) ORDER BY st.sort, st.name, st.id) AS staff
  FROM sbk_staff_services ss JOIN sbk_staff st ON st.id = ss.staff_id
  WHERE st.active AND st.bookable GROUP BY ss.service_id) x`

const bookableStaffSQL = `SELECT coalesce(jsonb_agg(entry_id ORDER BY entry_id), '[]'::jsonb)
FROM sbk_staff WHERE active AND bookable AND entry_id IS NOT NULL`

func loadMenu() ([]menuItem, error) {
	es, err := listEntries(serviceSchema)
	if err != nil {
		return nil, err
	}
	facts := map[string]priceFacts{}
	if err := dbJSON(allPriceFactsSQL, &facts); err != nil {
		return nil, err
	}
	staff := map[string][]staffRef{}
	if err := dbJSON(allStaffLinesSQL, &staff); err != nil {
		return nil, err
	}
	return buildMenu(es, facts, staff, loadSettings().Currency), nil
}

func loadTeam() ([]teamItem, error) {
	es, err := listEntries(staffSchema)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := dbJSON(bookableStaffSQL, &ids); err != nil {
		return nil, err
	}
	bookable := make(map[string]bool, len(ids))
	for _, id := range ids {
		bookable[id] = true
	}
	return buildTeam(es, bookable), nil
}

// buildMenu keeps the published services, orders them and groups them by
// category: categories follow their first service, services without a
// category come last.
func buildMenu(es []entry, facts map[string]priceFacts, staff map[string][]staffRef, cur string) []menuItem {
	var pub []entry
	for _, e := range es {
		if e.Status == "published" && serviceIDPattern.MatchString(e.ID) && strings.TrimSpace(e.Name) != "" {
			pub = append(pub, e)
		}
	}
	sortEntries(pub)
	var cats []string
	byCat := map[string][]menuItem{}
	for _, e := range pub {
		cat, _ := e.Attributes["category"].(string)
		cat = clip(strings.TrimSpace(cat), 80)
		if _, seen := byCat[cat]; !seen && cat != "" {
			cats = append(cats, cat)
		}
		byCat[cat] = append(byCat[cat], menuItemOf(e, cat, facts, staff, cur))
	}
	var out []menuItem
	for _, c := range append(cats, "") {
		out = append(out, byCat[c]...)
	}
	return out
}

func menuItemOf(e entry, cat string, facts map[string]priceFacts, staff map[string][]staffRef, cur string) menuItem {
	f, found := facts[e.ID]
	if !found {
		if c, ok := attrCents(e.Attributes["price_from"], cur); ok {
			f = priceFacts{From: &c}
		}
	}
	to, hasTo := attrCents(e.Attributes["price_to"], cur)
	minutes, _ := attrInt(e.Attributes["duration_minutes"], 0, 1440)
	note, _ := e.Attributes["price_note"].(string)
	var meta []string
	if s := staffText(staff[e.ID]); s != "" {
		meta = append(meta, s)
	}
	if n := clip(strings.TrimSpace(note), 120); n != "" {
		meta = append(meta, n)
	}
	return menuItem{
		ID: e.ID, Slug: e.Slug, Path: e.Path, Name: strings.TrimSpace(e.Name), Category: cat,
		Price: priceText(f, to, hasTo, cur), Time: durationText(minutes), Meta: strings.Join(meta, " · "),
		Bookable: found && f.Active && f.Bookable,
	}
}

// buildTeam keeps the published team members in order.
func buildTeam(es []entry, bookable map[string]bool) []teamItem {
	var pub []entry
	for _, e := range es {
		if e.Status == "published" && e.ID != "" && strings.TrimSpace(e.Name) != "" {
			pub = append(pub, e)
		}
	}
	sortEntries(pub)
	out := make([]teamItem, 0, len(pub))
	for _, e := range pub {
		role, _ := e.Attributes["role"].(string)
		days, _ := e.Attributes["days_in"].(string)
		var specs []string
		if list, ok := e.Attributes["specialities"].([]any); ok {
			for _, v := range list {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" && len(specs) < 6 {
					specs = append(specs, strings.TrimSpace(s))
				}
			}
		}
		out = append(out, teamItem{
			ID: e.ID, Slug: e.Slug, Path: e.Path, Name: strings.TrimSpace(e.Name),
			Role: clip(strings.TrimSpace(role), 80), Specs: strings.Join(specs, ", "),
			Days: clip(strings.TrimSpace(days), 80), Photo: safePhoto(e.Attributes["photo"]),
			Bookable: bookable[e.ID], Video: e.Attributes["offers_video"] == true,
		})
	}
	return out
}

// sortEntries orders by the order attribute (missing last), then newest
// published, then id: core's attribute order and its tie-break.
func sortEntries(es []entry) {
	order := func(e entry) int {
		if n, ok := attrInt(e.Attributes["order"], 0, 100000); ok {
			return n
		}
		return 1 << 30
	}
	published := func(e entry) (time.Time, bool) {
		t, err := time.Parse(time.RFC3339Nano, e.PublishedAt)
		return t, err == nil
	}
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if oa, ob := order(a), order(b); oa != ob {
			return oa < ob
		}
		ta, okA := published(a)
		tb, okB := published(b)
		if okA != okB {
			return okA
		}
		if okA && !ta.Equal(tb) {
			return ta.After(tb)
		}
		return a.ID < b.ID
	})
}

// durationText writes minutes as "45 min", "1 h", "1 h 30", "2 h 05".
func durationText(min int) string {
	switch {
	case min <= 0:
		return ""
	case min < 60:
		return strconv.Itoa(min) + " min"
	case min%60 == 0:
		return strconv.Itoa(min/60) + " h"
	}
	return fmt.Sprintf("%d h %02d", min/60, min%60)
}

// staffText is the distinct roles of the people who do a service, their names
// when nobody has a role; at most staffLineMax, written "a, b or c".
func staffText(staff []staffRef) string {
	var roles, names []string
	seen := map[string]bool{}
	for _, s := range staff {
		if role := strings.TrimSpace(s.Role); role != "" && !seen[role] {
			seen[role] = true
			roles = append(roles, role)
		}
		if name := strings.TrimSpace(s.Name); name != "" {
			names = append(names, name)
		}
	}
	if len(roles) == 0 {
		roles = names
	}
	return joinOr(roles[:min(len(roles), staffLineMax)])
}

// safePhoto keeps an http(s) URL or a site-root path, nothing else.
func safePhoto(v any) string {
	s, _ := v.(string)
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
	case strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//"):
	default:
		return ""
	}
	if _, err := url.Parse(s); err != nil {
		return ""
	}
	return s
}
