package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// relinkHost runs relinkPosts for one not_auto create (id 3, created at
// created) against an entity published at published, and reports whether the
// cron went on to link it.
func relinkHost(t *testing.T, created, published time.Time, name string, taken bool) (linked bool) {
	t.Helper()
	h := newFakeHost(t)
	row, _ := json.Marshal([]pendingRow{{ID: 3, Kind: "create", Schema: "listing", Name: "Night Baker", State: "waiting_review", Reason: "not_auto",
		Attrs: map[string]any{"status": "open"}, CreatedAt: created.Format(time.RFC3339Nano)}})
	h.entities = func(fn string, args map[string]any) (string, error) {
		e, _ := json.Marshal(entityDTO{ID: "e1", SchemaSlug: "listing", Name: name, Status: "published",
			PublishedAt: published.Format(time.RFC3339Nano), Attributes: map[string]any{"status": "open"}})
		return string(e), nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_pending WHERE ") && strings.Contains(c.sql, "updated_at >"):
			return string(row), nil
		case c.sql == entryTakenSQL:
			if taken {
				return "true", nil
			}
			return "false", nil
		case strings.HasPrefix(c.sql, "SELECT "+pendingCols):
			linked = true // linkPost reads the row
		}
		return "null", nil
	}
	if err := relinkPosts(defaultSettings()); err != nil {
		t.Fatal(err)
	}
	return linked
}

func TestRelinkRequiresProvenance(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name      string
		published time.Time
		entity    string
		taken     bool
		want      bool
	}{
		{"its own entry", created.Add(time.Minute), "Night Baker", false, true},
		{"published before the post", created.Add(-24 * time.Hour), "Night Baker", false, false},
		{"another name", created.Add(time.Minute), "Barista", false, false},
		{"held by a manager or an expiry row", created.Add(time.Minute), "Night Baker", true, false},
	} {
		if got := relinkHost(t, created, c.published, c.entity, c.taken); got != c.want {
			t.Errorf("%s: linkPost reached = %v, want %v", c.name, got, c.want)
		}
	}
}

// relinkDates runs the cron for a post whose valid_through is posted against
// an entity that carries live, and returns whether it linked and the
// end-date refresh statements it ran.
func relinkDates(t *testing.T, posted, live, otherLive string) (linked bool, refreshed []string) {
	t.Helper()
	h := newFakeHost(t)
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	row, _ := json.Marshal([]pendingRow{{ID: 3, Kind: "create", Schema: "listing", Name: "Night Baker", State: "ready",
		Attrs:     map[string]any{"status": "open", validThroughAttr: posted},
		CreatedAt: created.Format(time.RFC3339Nano)}})
	h.entities = func(fn string, args map[string]any) (string, error) {
		e, _ := json.Marshal(entityDTO{ID: "e1", SchemaSlug: "listing", Name: "Night Baker", Status: "published",
			PublishedAt: created.Add(time.Minute).Format(time.RFC3339Nano),
			Attributes:  map[string]any{"status": otherLive, validThroughAttr: live}})
		return string(e), nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_pending WHERE ") && strings.Contains(c.sql, "updated_at >"):
			return string(row), nil
		case c.sql == entryTakenSQL:
			return "false", nil
		case c.sql == linkPostSQL:
			return "7", nil
		case strings.HasPrefix(c.sql, "SELECT "+pendingCols):
			linked = true
			return string(row[1 : len(row)-1]), nil
		case strings.HasPrefix(c.sql, "UPDATE lst_entry_expiry SET ends_at"):
			refreshed = append(refreshed, c.sql)
		}
		return "null", nil
	}
	if err := relinkPosts(defaultSettings()); err != nil {
		t.Fatal(err)
	}
	return linked, refreshed
}

func TestRelinkAllowsRewrittenEndDate(t *testing.T) {
	if linked, refreshed := relinkDates(t, "2027-01-10", "2027-01-12", "open"); !linked || len(refreshed) == 0 {
		t.Errorf("later live valid_through: linked = %v, end date refreshes = %d; want linked and refreshed", linked, len(refreshed))
	}
	if linked, _ := relinkDates(t, "2027-01-10", "2027-01-08", "open"); linked {
		t.Error("an earlier live valid_through linked")
	}
	if linked, _ := relinkDates(t, "2027-01-10", "2027-01-12", "closed"); linked {
		t.Error("a different other attribute linked")
	}
}
