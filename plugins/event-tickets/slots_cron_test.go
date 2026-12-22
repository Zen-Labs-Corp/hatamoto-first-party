package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// slotCronHost fakes the host for the slot step and the upkeep after it. The
// clock moves by tick on every call.
type slotCronHost struct {
	due   string // answer of the due list
	tick  time.Duration
	clock time.Time
	calls []call
}

func newSlotCronHost(t *testing.T) *slotCronHost {
	h := &slotCronHost{due: `[{"id":1,"tz":"UTC"},{"id":2,"tz":"Mars/Base"},{"id":3,"tz":"Europe/Lisbon"}]`,
		clock: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
	now = func() time.Time { return h.clock }
	orig := callHost
	t.Cleanup(func() { now = time.Now; callHost = orig })
	callHost = func(fn string, args, out any) error {
		h.clock = h.clock.Add(h.tick)
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		h.calls = append(h.calls, call{fn, sql, ar})
		cell := func(v string) error { return jsonInto(`{"rows":[[`+v+`]]}`, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return jsonInto(`{}`, out)
		case strings.Contains(sql, "jsonb_agg(jsonb_build_object('id'"):
			return cell(h.due)
		case strings.HasPrefix(sql, "WITH sc AS"):
			return cell(`{"inserted":3,"done":1}`)
		case strings.HasPrefix(sql, "DELETE FROM slots"):
			return jsonInto(`{"rows_affected":0}`, out)
		case strings.HasPrefix(sql, "UPDATE orders SET name"), strings.HasPrefix(sql, "UPDATE "), strings.HasPrefix(sql, "DELETE FROM"):
			return jsonInto(`{"rows_affected":0}`, out)
		case strings.Contains(sql, "FROM events WHERE entity_id"), strings.Contains(sql, "SELECT DISTINCT event_id FROM ticket_types"):
			return cell(`[]`)
		}
		return cell(`[]`)
	}
	return h
}

func (h *slotCronHost) index(prefix string) int {
	for i, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			return i
		}
	}
	return -1
}

func (h *slotCronHost) count(prefix string) int {
	n := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			n++
		}
	}
	return n
}

func TestMaintainCronRunsSlotStepFirstThenUpkeep(t *testing.T) {
	h := newSlotCronHost(t)
	maintainCron()
	slot, upkeep := h.index("WITH sc AS"), h.index("UPDATE orders SET name")
	if slot < 0 || upkeep < 0 || slot > upkeep {
		t.Fatalf("slot step at %d, upkeep at %d", slot, upkeep)
	}
	if h.count("WITH sc AS") != 2 {
		t.Errorf("%d schedules made, want 2: the Mars/Base one is skipped without a statement", h.count("WITH sc AS"))
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH sc AS") && c.args[0] == int64(2) {
			t.Error("the schedule with a bad zone was sent to the database")
		}
	}
	if h.index("DELETE FROM slots") < 0 {
		t.Error("no clean-up statement")
	}
}

func TestSlotsStepStopsWhenItsBudgetIsUsed(t *testing.T) {
	h := newSlotCronHost(t)
	h.tick = slotBudget // the first call uses the whole budget
	slotsStep(loadSettings(), slotBudget)
	if h.count("WITH sc AS") != 0 || h.count("DELETE FROM slots") != 0 {
		t.Errorf("a slot statement started after the budget: %d %d", h.count("WITH sc AS"), h.count("DELETE FROM slots"))
	}
}

func TestMaintainCronKeepsUpkeepWhenTimeIsLeft(t *testing.T) {
	h := newSlotCronHost(t)
	h.tick = time.Millisecond
	maintainCron()
	if h.count("UPDATE orders SET name") != 1 {
		t.Errorf("upkeep did not run: %d", h.count("UPDATE orders SET name"))
	}
}

func TestMaterialiseStatementShape(t *testing.T) {
	h := newSlotCronHost(t)
	materialiseSlots(180, func() bool { return false })
	m := h.calls[h.index("WITH sc AS")]
	for _, want := range []string{"ON CONFLICT (entity_id, starts_at) DO NOTHING", "AT TIME ZONE", "= ANY (d.closed_dates)", "d.weekdays::int[]", "FOR UPDATE SKIP LOCKED"} {
		if !strings.Contains(m.sql, want) {
			t.Errorf("the materialise statement lacks %q", want)
		}
	}
	cleanSlots(func() bool { return false })
	c := h.calls[h.index("DELETE FROM slots")]
	for _, want := range []string{"LIMIT $2", "NOT EXISTS (SELECT 1 FROM orders", "s.taken = 0"} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("the clean-up statement lacks %q", want)
		}
	}
}

func TestDueQueryLeavesOutSchedulesFilledToTheirEnd(t *testing.T) {
	h := newSlotCronHost(t)
	materialiseSlots(180, func() bool { return false })
	q := h.calls[h.index("SELECT coalesce(jsonb_agg")]
	if !strings.Contains(q.sql, "coalesce(ends_on, 'infinity'::date)") {
		t.Errorf("the due query does not stop at ends_on: %s", q.sql)
	}
}

func TestMaintainCronSkipsSlotStepWhenSettingsFail(t *testing.T) {
	h := newSlotCronHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return errors.New("unavailable")
		}
		return inner(fn, args, out)
	}
	maintainCron()
	for _, p := range []string{"SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'tz'", "WITH sc AS", "DELETE FROM slots", "WITH due AS"} {
		if h.index(p) >= 0 {
			t.Errorf("a slot statement (%s) ran without settings", p)
		}
	}
	if h.index("UPDATE orders SET name") < 0 {
		t.Error("the upkeep did not run")
	}
}
