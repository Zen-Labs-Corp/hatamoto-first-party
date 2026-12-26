package main

import (
	"errors"
	"strconv"
	"time"
)

const maxSectionDivisions = 12

// tablesPage is the page /tables: the standings section, headed "Tables" when
// the page had no such block.
var tablesPage = listPage{section: "standings_table", title: "Tables"}

// standingsContent is the content of the standings_table section. query holds
// the page_query keys "season" and "competition"; junk is ignored. It fails
// open: a database error gives a short note, never an error.
func standingsContent(query map[string]string) map[string]any {
	season, _ := parseID(query["season"])
	competition, _ := parseID(query["competition"])
	unavailable := map[string]any{"empty": "Tables are not available right now."}
	list, err := listDivisions(season, competition)
	if err != nil {
		logWarn("fixtures: tables list failed: " + hostCode(err))
		return unavailable
	}
	if len(list) > maxSectionDivisions {
		list = list[:maxSectionDivisions]
	}
	loc, _ := siteLocation(loadSettings())
	tables := make([]map[string]any, 0, len(list))
	for _, d := range list {
		t, err := loadDivisionData(d.ID, loc)
		if errors.Is(err, errNoRows) {
			continue
		}
		if err != nil {
			logWarn("fixtures: table load failed: " + hostCode(err))
			return unavailable
		}
		lines := t.Deductions
		if lines == nil {
			lines = []string{}
		}
		tables = append(tables, map[string]any{"title": t.Title, "manual": t.Manual, "updated": updatedLabel(t),
			"rows": rowViews(t.Rows), "deductions": lines})
	}
	return map[string]any{"tables": tables, "empty": "No tables yet."}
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
