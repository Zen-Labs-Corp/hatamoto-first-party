package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// withSubmissions answers forms.submissions from a newest-first list of ids and
// delegates every other host function to the fake already installed.
func withSubmissions(t *testing.T, all []string, calls *[]int) {
	t.Helper()
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnFormsSubmissions {
			return inner(fn, args, out)
		}
		a := args.(map[string]any)
		offset := a["offset"].(int)
		if calls != nil {
			*calls = append(*calls, offset)
		}
		var items []string
		for i := offset; i < len(all) && i < offset+a["limit"].(int); i++ {
			id := all[i]
			if strings.HasPrefix(id, "n") {
				items = append(items, fmt.Sprintf(`{"id":%s,"status":"new","data":{"name":"x"},"created_at":"2027-01-01T00:00:00Z"}`, id[1:]))
			} else {
				items = append(items, fmt.Sprintf(`{"id":%q,"status":"new","data":{},"created_at":"2027-01-01T00:00:00Z"}`, id))
			}
		}
		return json.Unmarshal([]byte(fmt.Sprintf(`{"items":[%s],"total":%d}`, strings.Join(items, ","), len(all))), out)
	}
}

func subIDs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("s%d", i)
	}
	return out
}

func TestSubmissionsFoundOnSecondPage(t *testing.T) {
	newFakeHost(t)
	var offsets []int
	withSubmissions(t, subIDs(250), &offsets)
	found, complete, err := findSubmissions("f", []string{"s5", "s150"}, 10, now().Add(time.Minute))
	if err != nil || !complete || len(found) != 2 || found["s150"].ID != "s150" {
		t.Fatalf("found %v complete %v err %v", found, complete, err)
	}
	if len(offsets) != 2 || offsets[1] != 100 {
		t.Errorf("offsets = %v", offsets)
	}
}

func TestSubmissionsQuotedAndBareIDs(t *testing.T) {
	newFakeHost(t)
	withSubmissions(t, []string{"n42", "abc"}, nil)
	found, complete, err := findSubmissions("f", []string{"42", "abc"}, 5, now().Add(time.Minute))
	if err != nil || !complete || len(found) != 2 {
		t.Fatalf("found %v complete %v err %v", found, complete, err)
	}
}

func TestSubmissionsStopsAtTotal(t *testing.T) {
	newFakeHost(t)
	var offsets []int
	withSubmissions(t, subIDs(150), &offsets)
	found, complete, err := findSubmissions("f", []string{"gone"}, 10, now().Add(time.Minute))
	if err != nil || !complete || len(found) != 0 || len(offsets) != 2 {
		t.Fatalf("found %v complete %v err %v offsets %v", found, complete, err, offsets)
	}
}

func TestSubmissionsStopsAtMaxPages(t *testing.T) {
	newFakeHost(t)
	var offsets []int
	withSubmissions(t, subIDs(500), &offsets)
	_, complete, err := findSubmissions("f", []string{"gone"}, 2, now().Add(time.Minute))
	if err != nil || complete || len(offsets) != 2 {
		t.Fatalf("complete %v err %v offsets %v", complete, err, offsets)
	}
}

func TestSubmissionsDeadline(t *testing.T) {
	newFakeHost(t)
	var offsets []int
	withSubmissions(t, subIDs(500), &offsets)
	_, complete, err := findSubmissions("f", []string{"gone"}, 10, now().Add(-time.Second))
	if err != nil || complete || len(offsets) != 0 {
		t.Fatalf("complete %v err %v offsets %v", complete, err, offsets)
	}
}

func TestSubmissionsNoIDsNoCall(t *testing.T) {
	newFakeHost(t)
	var offsets []int
	withSubmissions(t, subIDs(5), &offsets)
	if _, complete, _ := findSubmissions("f", nil, 3, now().Add(time.Minute)); !complete || len(offsets) != 0 {
		t.Errorf("complete %v offsets %v", complete, offsets)
	}
}

func TestSubmissionsNotFoundPassedThrough(t *testing.T) {
	newFakeHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnFormsSubmissions {
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return inner(fn, args, out)
	}
	if _, _, err := findSubmissions("f", []string{"a"}, 3, now().Add(time.Minute)); !isNotFound(err) {
		t.Errorf("err = %v", err)
	}
}

func TestFieldText(t *testing.T) {
	data := map[string]any{
		"s": "  hello\x00 world ", "n": 42.5, "b": true, "l": []any{"a", "b", 3.0},
		"m": map[string]any{"x": 1}, "multi": "a\r\nb\x07c", "long": strings.Repeat("é", 50),
	}
	for _, c := range []struct {
		key   string
		lines bool
		max   int
		want  string
	}{
		{"s", false, 100, "hello  world"},
		{"n", false, 100, "42.5"},
		{"b", false, 100, "true"},
		{"l", false, 100, "a, b, 3"},
		{"m", false, 100, ""},
		{"missing", false, 100, ""},
		{"multi", true, 100, "a\nb c"},
		{"multi", false, 100, "a  b c"},
		{"long", false, 10, strings.Repeat("é", 10)},
	} {
		if got := fieldText(data, c.key, c.lines, c.max); got != c.want {
			t.Errorf("fieldText(%s) = %q, want %q", c.key, got, c.want)
		}
	}
}
