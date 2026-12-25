package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

func adminJSON(t *testing.T, method, pattern, body string, values map[string]string, query string, want int) map[string]any {
	t.Helper()
	r := adminReq(method, pattern, body, values)
	if query != "" {
		r.Query = map[string][]string{}
		for _, kv := range splitQuery(query) {
			r.Query[kv[0]] = []string{kv[1]}
		}
	}
	resp, err := serve(r)
	if err != nil || resp.Status != want {
		t.Fatalf("%s %s = %d %s, %v, want %d", method, pattern, resp.Status, resp.Body, err, want)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &m)
	return m
}

// The admin routes against a real database: hold, a second hold refused, the
// calendar JSON, extend, release, close and reopen, the queue.
func TestPGDatesAdminFlow(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room"}`
	seedResources(t, e)
	reqs := seedRequests(t, e, 2)
	day := guardDay(2)
	month := day[:7]
	id := func(n int64) map[string]string { return map[string]string{"id": strconv.FormatInt(n, 10)} }

	body := `{"resource":"hall","date":"` + day + `","request_id":` + strconv.FormatInt(reqs[0], 10) + `}`
	adminJSON(t, "POST", "/admin/dates/hold", body, nil, "", http.StatusOK)
	adminJSON(t, "POST", "/admin/dates/hold", `{"resource":"lawn","date":"`+day+`","request_id":`+strconv.FormatInt(reqs[1], 10)+`}`, nil, "", http.StatusConflict)
	adminJSON(t, "POST", "/admin/dates/hold", `{"resource":"ghost","date":"`+day+`","request_id":1}`, nil, "", http.StatusBadRequest)
	adminJSON(t, "POST", "/admin/dates/hold", `{"resource":"bar","date":"`+day+`","request_id":99999}`, nil, "", http.StatusNotFound)

	adminJSON(t, "POST", "/admin/queue", `{"resource":"hall","date":"`+day+`","request_id":`+strconv.FormatInt(reqs[1], 10)+`}`, nil, "", http.StatusOK)
	adminJSON(t, "POST", "/admin/queue", `{"resource":"hall","date":"`+day+`","request_id":`+strconv.FormatInt(reqs[1], 10)+`}`, nil, "", http.StatusConflict)

	cal := adminJSON(t, "GET", "/admin/calendar", "", nil, "month="+month, http.StatusOK)
	cells := cal["cells"].([]any)
	if len(cells) != 3 {
		t.Fatalf("cells = %d, want the hall and its two covered rows", len(cells))
	}
	var holdID int64
	for _, c := range cells {
		cell := c.(map[string]any)
		if cell["resource"] == "hall" {
			holdID = int64(cell["id"].(float64))
			if cell["name"] != "Priya Shah" || cell["state"] != "held" || cell["queue"].(float64) != 1 || cell["days_left"] == nil {
				t.Errorf("hall cell = %v", cell)
			}
		}
	}
	if q := cal["queue"].([]any); len(q) != 1 {
		t.Errorf("queue = %v", q)
	}
	if cal["ending_this_week"].(float64) != 0 {
		t.Errorf("ending_this_week = %v", cal["ending_this_week"])
	}
	if len(cal["resources"].([]any)) != 3 || len(cal["feeds"].([]any)) != 4 {
		t.Errorf("resources/feeds = %v / %v", cal["resources"], cal["feeds"])
	}

	adminJSON(t, "POST", "/admin/dates/{id}/extend", `{"days":3}`, id(holdID), "", http.StatusOK)
	adminJSON(t, "POST", "/admin/dates/{id}/extend", "", id(holdID+1000), "", http.StatusNotFound)
	adminJSON(t, "POST", "/admin/dates/{id}/release", "", id(holdID), "", http.StatusOK)
	adminJSON(t, "POST", "/admin/dates/{id}/release", "", id(holdID), "", http.StatusNotFound)
	// The release offered the date to the request in the queue.
	if n := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'hall' AND state = 'held' AND request_id = $1`, reqs[1]); n != 1 {
		t.Fatalf("the queue head did not get the date: %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM date_queue`); n != 0 {
		t.Errorf("queue rows = %d after the hand-over", n)
	}
	adminJSON(t, "POST", "/admin/dates/{id}/release", "", id(count(t, e, `SELECT id FROM dates WHERE resource = 'hall'`)), "", http.StatusOK)
	if n := count(t, e, `SELECT count(*) FROM dates`); n != 0 {
		t.Errorf("rows after release = %d, covered rows must go too", n)
	}

	adminJSON(t, "POST", "/admin/dates/close", `{"resource":"","date":"`+day+`","label":"Maintenance"}`, nil, "", http.StatusOK)
	if n := count(t, e, `SELECT count(*) FROM dates WHERE state = 'closed'`); n != 3 {
		t.Errorf("closed = %d", n)
	}
	adminJSON(t, "POST", "/admin/dates/hold", body, nil, "", http.StatusConflict)
	closedID := count(t, e, `SELECT min(id) FROM dates`)
	adminJSON(t, "POST", "/admin/dates/{id}/reopen", "", id(closedID), "", http.StatusOK)
	adminJSON(t, "POST", "/admin/dates/{id}/reopen", "", id(closedID), "", http.StatusNotFound)

	adminJSON(t, "POST", "/admin/queue", `{"resource":"hall","date":"`+day+`","request_id":`+strconv.FormatInt(reqs[1], 10)+`}`, nil, "", http.StatusOK)
	qid := count(t, e, `SELECT id FROM date_queue`)
	adminJSON(t, "POST", "/admin/queue/{id}/remove", "", id(qid), "", http.StatusOK)
	adminJSON(t, "POST", "/admin/queue/{id}/remove", "", id(qid), "", http.StatusNotFound)
	adminJSON(t, "POST", "/admin/dates/hold", `{"resource":"hall","date":"2001-01-01","request_id":1}`, nil, "", http.StatusBadRequest)
}
