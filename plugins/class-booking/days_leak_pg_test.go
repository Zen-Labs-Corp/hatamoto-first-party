package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestDaySessionsStayOffClassSurfaces: a day session shares the class and the
// instructor of a class session here on purpose, so only the kind filter keeps
// it off the schedule window, the template funcs, JSON-LD and the front desk.
func TestDaySessionsStayOffClassSurfaces(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC"}`
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	start := time.Now().UTC().Add(30 * time.Hour).Truncate(time.Minute)
	classID := seedSession(t, e, "c1", 10, start)
	dayID := seedSession(t, e, "c1", 10, start.Add(time.Hour))
	seed(t, e, `UPDATE cb_sessions SET kind = 'day', class_name = 'Desk day' WHERE id = $1`, dayID)

	rows, latest, err := loadWindow(start.Add(-24*time.Hour), start.Add(72*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != classID {
		t.Errorf("schedule window = %+v, want only session %d", rows, classID)
	}
	if latest == nil || !latest.Equal(start) {
		t.Errorf("latest = %v, want %v (the day session starts later)", latest, start)
	}

	for _, fn := range []string{"next_sessions", "teaches"} {
		got := runFunc(t, fn, `["`+map[string]string{"next_sessions": "c1", "teaches": "i1"}[fn]+`"]`)
		if strings.Contains(got, "Desk day") || strings.Count(got, ":") != 1 {
			t.Errorf("%s = %q, want the class session only", fn, got)
		}
	}

	for name, doc := range map[string]func() map[string]any{
		"schedule": func() map[string]any { out, _ := enrichEvents(scheduleDoc()); return out.Doc },
		"class":    func() map[string]any { out, _ := enrichEvents(classDoc()); return out.Doc },
	} {
		raw, _ := json.Marshal(doc())
		if strings.Contains(string(raw), "Desk day") || strings.Count(string(raw), `"@type":"Event"`) != 1 {
			t.Errorf("%s JSON-LD = %s, want one class event", name, raw)
		}
	}

	day := start.Format(dayLayout)
	code, body := adminGet(t, "/admin/today", nil, asEditor, map[string][]string{"day": {day}})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	if list, _ := body["sessions"].([]any); len(list) != 1 || list[0].(map[string]any)["class_name"] != "Class c1" {
		t.Errorf("front desk = %v, want the class session only", body["sessions"])
	}
}
