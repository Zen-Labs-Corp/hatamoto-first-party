package main

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

const walkEntries = `{"items":[{"slug":"w","name":"Guided walk","status":"published","attributes":{"code":"guided-walk","summary":"A slow loop","guests_min":1,"guests_max":8,"duration_minutes":120,"price_options":[{"label":"Adult","price":"25"},{"label":"Child","price":"10"}]}}],"next_cursor":null}`

// pickHost answers /reserve with the given picker row and one guided-walk entry.
func pickHost(t *testing.T, pick string, pickErr error) *flowHost {
	h := newFlowHost(t, nil)
	h.entities = func(_ string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return walkEntries, nil
		}
		return "null", nil
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "SELECT jsonb_build_object(\n 'codes'"):
			return pick, pickErr
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences"):
			return `{"id":4,"code":"guided-walk","name":"Guided walk","service_id":1,"area_id":null,"weekdays":[5],"times":["19:30"],"online":true}`, nil
		}
		return inner(c)
	}
	return h
}

func reserveContent(t *testing.T, q map[string]string) map[string]any {
	t.Helper()
	out, err := pageFilter(pageIn("/reserve", q))
	if err != nil {
		t.Fatal(err)
	}
	return placed(t, out, "tb_slots").Content
}

func TestReservePickerExperienceOnly(t *testing.T) {
	pickHost(t, `{"codes":["guided-walk"],"tables":false}`, nil)
	c := reserveContent(t, map[string]string{"date": "2027-01-15", "party": "2"})
	list, _ := c["experiences"].([]map[string]any)
	if len(list) != 1 || list[0]["name"] != "Guided walk" || list[0]["facts"] != "From €10 per guest, 1 to 8 guests, 2 h" ||
		!strings.Contains(list[0]["href"].(string), "exp=guided-walk&party=2") || c["no_tables"] != true || c["venue"] != "Book online" {
		t.Fatalf("content = %v", c)
	}
	for _, k := range []string{"areas", "enquire_href", "enquire_text", "empty_text", "walkin_note", "services"} {
		if _, ok := c[k]; ok {
			t.Errorf("experience-only page has %q", k)
		}
	}
}

func TestReservePickerMixed(t *testing.T) {
	pickHost(t, `{"codes":["guided-walk"],"tables":true}`, nil)
	c := reserveContent(t, map[string]string{"date": "2027-01-15", "party": "2"})
	if _, ok := c["experiences"]; !ok || c["no_tables"] != nil || c["areas"] == nil || c["services"] == nil || c["enquire_href"] == nil || c["venue"] != "Book a table" {
		t.Fatalf("mixed content = %v", c)
	}
}

func TestReservePickerFailsOpen(t *testing.T) {
	newFlowHost(t, nil)
	want := reserveContent(t, map[string]string{"date": "2027-01-15", "party": "2"})
	pickHost(t, "null", errors.New("db down"))
	got := reserveContent(t, map[string]string{"date": "2027-01-15", "party": "2"})
	if _, ok := got["experiences"]; ok {
		t.Error("experiences listed after a host error")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("content = %v, want the table page %v", got, want)
	}
}

func TestReservePickerLargeGroup(t *testing.T) {
	pickHost(t, `{"codes":["guided-walk"],"tables":false}`, nil)
	out, _ := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "12"}))
	if placed(t, out, "tb_notice").Content["title"] != "Larger groups" {
		t.Error("a large party in experience mode must get the larger groups notice")
	}
}

func TestReserveExperienceWording(t *testing.T) {
	pickHost(t, `{"codes":["guided-walk"],"tables":false}`, nil)
	c := reserveContent(t, map[string]string{"date": "2027-01-15", "party": "2", "exp": "guided-walk"})
	if c["venue"] != "Book online" || c["exp_facts"] != "From €10 per guest, 1 to 8 guests, 2 h" || strings.Contains(c["empty_text"].(string), "table") {
		t.Errorf("content = %v", c)
	}
	if _, ok := c["experiences"]; ok {
		t.Error("the picker is shown for a chosen experience")
	}
}

func TestExpPickSQLGuardWords(t *testing.T) { assertGuardWords(t, expPickSQL) }
