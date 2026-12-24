package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

type builderCall struct {
	sql  string
	args []any
}

// builderHost fakes settings.get and db.query and records the queries.
func builderHost(t *testing.T, cell string, dbErr error) *[]builderCall {
	t.Helper()
	var calls []builderCall
	callHost = func(fn string, in, out any) error {
		switch fn {
		case "settings.get":
			return json.Unmarshal([]byte(`{"tracks":[{"name":"Web","colour":""}]}`), out)
		case "db.query":
			m := in.(map[string]any)
			calls = append(calls, builderCall{m["sql"].(string), m["args"].([]any)})
			if dbErr != nil {
				return dbErr
			}
			return json.Unmarshal([]byte(`{"rows":[[`+cell+`]]}`), out)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return &calls
}

func askBuilder(t *testing.T, q sdk.BuilderDataQuery) sdk.BuilderDataResult {
	t.Helper()
	out := fire(t, sdk.BuilderData.Export(), sdk.BuilderDataRequest{Language: "en", Requests: []sdk.BuilderDataQuery{q}})
	var back sdk.BuilderDataRequest
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Results) != 1 {
		t.Fatalf("results = %+v", back.Results)
	}
	return back.Results[0]
}

func TestBuilderDayFilter(t *testing.T) {
	calls := builderHost(t, oneSession, nil)
	res := askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions, Params: map[string]any{"day": "2026-06-04"}})
	if len(*calls) != 1 || !strings.Contains((*calls)[0].sql, "s.day = $1::date") || (*calls)[0].args[0] != "2026-06-04" {
		t.Errorf("calls = %+v", *calls)
	}
	if len(res.Items) != 1 || res.Items[0].Title != "Talk" || res.Items[0].URL != "/s/talk" {
		t.Errorf("items = %+v", res.Items)
	}
	calls = builderHost(t, `[]`, nil)
	askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions, Params: map[string]any{"day": "x'; drop"}})
	if strings.Contains((*calls)[0].sql, "s.day = ") {
		t.Errorf("a bad day filtered: %s", (*calls)[0].sql)
	}
}

func TestBuilderTrackFilterCaseInsensitive(t *testing.T) {
	calls := builderHost(t, `[]`, nil)
	askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions, Params: map[string]any{"track": " wEB "}})
	c := (*calls)[0]
	if !strings.Contains(c.sql, "lower(s.track) = lower($1)") || c.args[0] != "Web" {
		t.Errorf("call = %+v", c)
	}
}

func TestBuilderLimitClamp(t *testing.T) {
	for _, limit := range []int{0, 100, -1} {
		calls := builderHost(t, `[]`, nil)
		askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions, Limit: limit})
		if got := (*calls)[0].args; !reflect.DeepEqual(got, []any{48}) {
			t.Errorf("limit %d: args = %v", limit, got)
		}
	}
	calls := builderHost(t, `[]`, nil)
	askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions, Params: map[string]any{"limit": float64(5)}})
	if got := (*calls)[0].args; !reflect.DeepEqual(got, []any{5}) {
		t.Errorf("param limit: args = %v", got)
	}
}

func TestBuilderLimitArg(t *testing.T) {
	calls := builderHost(t, `[]`, nil)
	askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions, Limit: 3})
	c := (*calls)[0]
	if !reflect.DeepEqual(c.args, []any{3}) || !strings.HasSuffix(c.sql, "LIMIT $1) t") {
		t.Errorf("call = %+v", c)
	}
}

func TestBuilderOtherSourceUntouched(t *testing.T) {
	callHost = func(fn string, _, _ any) error { t.Errorf("host called: %s", fn); return nil }
	req := sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "a", Source: "ext.other.things"}}}
	out := fire(t, sdk.BuilderData.Export(), req)
	var back sdk.BuilderDataRequest
	if err := json.Unmarshal(out, &back); err != nil || len(back.Results) != 0 {
		t.Errorf("back = %+v, %v", back, err)
	}
}

func TestBuilderDBErrorEmpty(t *testing.T) {
	builderHost(t, ``, errors.New("pq: secret detail"))
	res := askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions})
	if res.ID != "a" || len(res.Items) != 0 || res.Error != "" || res.Value != "" {
		t.Errorf("res = %+v", res)
	}
}

func TestBuilderAttrKeys(t *testing.T) {
	builderHost(t, strings.Replace(oneSession, `"kind":"session",`, `"kind":"session","email":"a@example.org",`, 1), nil)
	res := askBuilder(t, sdk.BuilderDataQuery{ID: "a", Source: sourceSessions})
	want := map[string]string{
		"when": "Thu 4 June, 10:30-11:00", "day": "2026-06-04", "start": "10:30", "end": "11:00",
		"room": "studio", "track": "web", "format": "talk", "speakers": "Ann, Bo",
	}
	if len(res.Items) != 1 || !reflect.DeepEqual(res.Items[0].Attrs, want) {
		t.Errorf("items = %+v", res.Items)
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), "@") {
		t.Errorf("email leaked: %s", b)
	}
}
