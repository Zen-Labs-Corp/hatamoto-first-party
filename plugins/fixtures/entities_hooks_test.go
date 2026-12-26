package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestHookIgnoresOtherSchemas(t *testing.T) {
	noHostCalls(t)
	for _, schema := range []string{"match", "post", ""} {
		e := sdk.EntityEvent{ID: "e1", SchemaSlug: schema, Slug: "s", Name: "N"}
		if err := onEntityChanged(e); err != nil {
			t.Fatal(err)
		}
		if err := onEntityDeleted(e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHookTeamUpdatesByEntityID(t *testing.T) {
	calls := fakeHost(func(string, string, any) error { return nil })
	if err := onEntityChanged(sdk.EntityEvent{ID: "t1", SchemaSlug: "team", Slug: "new-slug", Name: "New Name"}); err != nil {
		t.Fatal(err)
	}
	got := dbCalls(*calls)
	if len(got) != 1 || !strings.Contains(got[0].args["sql"].(string), "UPDATE fx_sides SET team_slug") {
		t.Fatalf("calls %v", got)
	}
	if a := got[0].args["args"].([]any); a[0] != "t1" || a[1] != "new-slug" || a[2] != "New Name" {
		t.Fatalf("args %v", a)
	}
	*calls = nil
	_ = onEntityDeleted(sdk.EntityEvent{ID: "t1", SchemaSlug: "team"})
	if got := dbCalls(*calls); len(got) != 1 || !strings.Contains(got[0].args["sql"].(string), "team_entity_id = NULL") {
		t.Fatalf("delete calls %v", got)
	}
}

func TestHookVenueTouchesSidesAndMatches(t *testing.T) {
	calls := fakeHost(func(string, string, any) error { return nil })
	_ = onEntityChanged(sdk.EntityEvent{ID: "v1", SchemaSlug: "venue", Slug: "ground", Name: "Ground"})
	_ = onEntityDeleted(sdk.EntityEvent{ID: "v1", SchemaSlug: "venue"})
	var tables []string
	for _, c := range dbCalls(*calls) {
		sql := c.args["sql"].(string)
		tables = append(tables, strings.Fields(sql)[1])
	}
	if strings.Join(tables, ",") != "fx_sides,fx_matches,fx_sides,fx_matches" {
		t.Fatalf("statements touched %v", tables)
	}
}

func TestHookFailsOpenAndLogsNoName(t *testing.T) {
	calls := fakeHost(func(fn, _ string, _ any) error {
		if fn == sdk.FnLog {
			return nil
		}
		return &sdk.HostError{Code: sdk.ErrInternal, Message: "boom Secret FC"}
	})
	if err := onEntityChanged(sdk.EntityEvent{ID: "t1", SchemaSlug: "team", Slug: "secret-fc", Name: "Secret FC"}); err != nil {
		t.Fatalf("hook returned %v", err)
	}
	logs := 0
	for _, c := range *calls {
		if c.fn == sdk.FnLog {
			logs++
			if msg := c.args["message"].(string); strings.Contains(msg, "Secret") || strings.Contains(msg, "secret") {
				t.Fatalf("log leaks the name: %s", msg)
			}
		}
	}
	if logs != 1 {
		t.Fatalf("%d log lines, want 1", logs)
	}
}

func TestMaintainAlwaysReturnsNil(t *testing.T) {
	fakeHost(func(string, string, any) error { return errors.New("everything is down") })
	if err := maintain(sdk.CronEvent{Name: "maintain"}); err != nil {
		t.Fatalf("maintain = %v", err)
	}
}

func TestMaintainFinishesWorkAndPrunes(t *testing.T) {
	calls := fakeHost(func(string, string, any) error { return nil })
	if err := maintain(sdk.CronEvent{Name: "maintain"}); err != nil {
		t.Fatal(err)
	}
	var sqls []string
	for _, c := range dbCalls(*calls) {
		sql, _ := c.args["sql"].(string)
		if sql == "" {
			continue // settings and site lookups
		}
		assertGuard(t, sql)
		sqls = append(sqls, sql[:30])
	}
	joined := strings.Join(sqls, "|")
	for _, want := range []string{"UPDATE fx_jobs j SET", "DELETE FROM fx_seasons", "DELETE FROM fx_jobs WHERE"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %s", want, joined)
		}
	}
}
