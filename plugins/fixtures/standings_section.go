package main

import (
	"net/url"
	"strconv"
	"time"
)

const maxSectionDivisions = 12

// tablesPage is the page /tables: the standings section, headed "Tables" when
// the page had no such block.
var tablesPage = listPage{section: "standings_table", title: "Tables"}

// maxTablesPage bounds the page number of the tables page.
const maxTablesPage = 50

// standingsContent is the content of the standings_table section. query holds
// the page_query keys "season", "competition" and "page"; junk is ignored. It
// fails open: a database error gives a short note, never an error.
func standingsContent(query map[string]string) map[string]any {
	season, _ := parseID(query["season"])
	competition, _ := parseID(query["competition"])
	page := 1
	if p := positiveInt(query["page"]); p > 1 && p <= maxTablesPage {
		page = int(p)
	}
	loc, tz := siteLocation(loadSettings())
	key := tablesKey(season, competition, page, tz)
	if content, ok := cachedContent(key); ok {
		return content
	}
	data, err := loadTablesData(season, competition, page)
	if err != nil {
		logWarn("fixtures: tables load failed: " + hostCode(err))
		return map[string]any{"empty": "Tables are not available right now."}
	}
	tables := make([]map[string]any, 0, len(data.Divisions))
	for _, d := range data.Divisions {
		t := buildDivisionTable(d.ID, d.divisionData, loc)
		lines := t.Deductions
		if lines == nil {
			lines = []string{}
		}
		tables = append(tables, map[string]any{"title": t.Title, "manual": t.Manual, "updated": updatedLabel(t),
			"rows": rowViews(t.Rows), "deductions": lines})
	}
	content := map[string]any{"tables": tables, "empty": "No tables yet."}
	if data.Total > maxSectionDivisions {
		from := (page-1)*maxSectionDivisions + 1
		to := min(page*maxSectionDivisions, data.Total)
		if from <= to {
			content["notice"] = "Showing " + strconv.Itoa(from) + "-" + strconv.Itoa(to) + " of " + strconv.Itoa(data.Total) + " divisions."
		}
	}
	if page > 1 {
		content["prev"] = map[string]any{"href": tablesHref(season, competition, page-1), "label": "Previous divisions"}
	}
	if page*maxSectionDivisions < data.Total {
		content["more"] = map[string]any{"href": tablesHref(season, competition, page+1), "label": "More divisions"}
	}
	if len(tables) > 0 {
		storeContent(key, data.Gen, content)
	}
	return content
}

// tablesHref is the tables page for a page of divisions, built from parsed numbers only.
func tablesHref(season, competition int64, page int) string {
	q := url.Values{}
	if season != 0 {
		q.Set("season", strconv.FormatInt(season, 10))
	}
	if competition != 0 {
		q.Set("competition", strconv.FormatInt(competition, 10))
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if len(q) == 0 {
		return "/tables"
	}
	return "/tables?" + q.Encode()
}

// updatedLabel is "Last updated 12 Dec" for a typed-in table, empty otherwise.
func updatedLabel(t divisionTable) string {
	if !t.Manual {
		return ""
	}
	d, err := time.Parse("2006-01-02", t.Updated)
	if err != nil {
		return ""
	}
	return "Last updated " + strconv.Itoa(d.Day()) + " " + d.Format("Jan")
}
