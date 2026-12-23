package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestCanMoveTable(t *testing.T) {
	allowed := map[string]bool{
		"new>quoted": true, "new>lost": true, "quoted>accepted": true,
		"quoted>lost": true, "accepted>done": true,
	}
	for _, from := range statuses {
		for _, to := range statuses {
			for _, owner := range []bool{true, false} {
				ok, msg := canMove(from, to, owner, "")
				if want := allowed[from+">"+to]; ok != want {
					t.Errorf("%s>%s owner=%v without reason: ok=%v", from, to, owner, ok)
				}
				if !ok && (msg == "" || strings.Contains(strings.ToLower(msg), "error") || strings.Contains(strings.ToLower(msg), "sql")) {
					t.Errorf("%s>%s: message %q", from, to, msg)
				}
				ok, _ = canMove(from, to, owner, "customer withdrew")
				want := allowed[from+">"+to] || (from == "accepted" && to == "lost" && owner)
				if ok != want {
					t.Errorf("%s>%s owner=%v with reason: ok=%v, want %v", from, to, owner, ok, want)
				}
			}
		}
	}
}

func TestMovesFrom(t *testing.T) {
	if got := strings.Join(movesFrom("new", false), ","); got != "quoted,lost" {
		t.Errorf("new -> %s", got)
	}
	if got := strings.Join(movesFrom("accepted", false), ","); got != "done" {
		t.Errorf("accepted (editor) -> %s", got)
	}
	if got := strings.Join(movesFrom("accepted", true), ","); got != "done,lost" {
		t.Errorf("accepted (owner) -> %s", got)
	}
	if got := movesFrom("lost", true); len(got) != 0 {
		t.Errorf("lost -> %v", got)
	}
}

// statusHost answers the status read with cur.
func statusHost(t *testing.T, cur string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `"` + cur + `"`, nil }
	return h
}

func execCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.dbCalls() {
		if c.fn == "db.exec" {
			out = append(out, c)
		}
	}
	return out
}

func TestStatusRoute409(t *testing.T) {
	h := statusHost(t, "done")
	resp := serveRequestStatus(req(owner, "5", `{"status":"new"}`))
	if resp.Status != http.StatusConflict || resp.Body != `{"error":"A done request cannot move to new.","ok":false}` {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	if len(execCalls(h)) != 0 {
		t.Fatal("a refused move must not write")
	}
	// quoted to quoted is a new version, not a status move.
	statusHost(t, "quoted")
	if resp := serveRequestStatus(req(owner, "5", `{"status":"quoted"}`)); resp.Status != 409 {
		t.Errorf("quoted>quoted -> %d", resp.Status)
	}
}

func TestStatusRouteAcceptedToLost(t *testing.T) {
	h := statusHost(t, "accepted")
	if resp := serveRequestStatus(req(editor, "5", `{"status":"lost","reason":"x"}`)); resp.Status != 409 {
		t.Errorf("editor -> %d", resp.Status)
	}
	if resp := serveRequestStatus(req(owner, "5", `{"status":"lost"}`)); resp.Status != 409 {
		t.Errorf("owner without reason -> %d", resp.Status)
	}
	if len(execCalls(h)) != 0 {
		t.Fatal("refused moves wrote")
	}
	resp := serveRequestStatus(req(owner, "5", `{"status":"lost","reason":" refunded "}`))
	if resp.Status != 200 {
		t.Fatalf("owner with reason -> %d %s", resp.Status, resp.Body)
	}
	ex := execCalls(h)
	if len(ex) != 1 {
		t.Fatalf("exec calls = %d", len(ex))
	}
	a := ex[0].args
	if a[1] != "accepted" || a[2] != "lost" || a[3] != "refunded" || a[4] != "u1" {
		t.Errorf("args = %v", a)
	}
	if !strings.Contains(ex[0].sql, "INSERT INTO request_events") || !strings.Contains(ex[0].sql, "UPDATE requests") {
		t.Error("status and event must be one statement")
	}
}

func TestStatusRouteLostRace(t *testing.T) {
	h := statusHost(t, "new")
	h.affected = func(call) int64 { return 0 }
	resp := serveRequestStatus(req(editor, "5", `{"status":"quoted"}`))
	if resp.Status != 409 || !strings.Contains(resp.Body, "Reload and try again.") {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
}

func TestStatusRouteBadInput(t *testing.T) {
	h := statusHost(t, "new")
	if resp := serveRequestStatus(req(nil, "5", `{"status":"quoted"}`)); resp.Status != 403 {
		t.Errorf("guest -> %d", resp.Status)
	}
	for name, body := range map[string]string{
		"unknown status": `{"status":"sent"}`,
		"unknown key":    `{"status":"quoted","x":1}`,
		"long reason":    `{"status":"lost","reason":"` + strings.Repeat("x", 201) + `"}`,
		"no body":        ``,
	} {
		if resp := serveRequestStatus(req(owner, "5", body)); resp.Status != 400 {
			t.Errorf("%s -> %d", name, resp.Status)
		}
	}
	if resp := serveRequestStatus(req(owner, "0", `{"status":"quoted"}`)); resp.Status != 404 {
		t.Errorf("bad id -> %d", resp.Status)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("bad input must not reach the database")
	}
	assertGuardWords(t, statusReadSQL)
	assertGuardWords(t, statusMoveSQL)

	h = newFakeHost(t) // no row
	if resp := serveRequestStatus(req(owner, "5", `{"status":"quoted"}`)); resp.Status != 404 {
		t.Errorf("missing request -> %d", resp.Status)
	}
}

func TestPGStatusMove(t *testing.T) {
	e := openPG(t)
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	id := count(t, e, `SELECT id FROM requests`)
	if resp := serveRequestStatus(req(editor, itoa(int(id)), `{"status":"quoted"}`)); resp.Status != 200 {
		t.Fatalf("move -> %d %s", resp.Status, resp.Body)
	}
	if resp := serveRequestStatus(req(editor, itoa(int(id)), `{"status":"lost","reason":"too far"}`)); resp.Status != 200 {
		t.Fatalf("lost -> %d %s", resp.Status, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM requests WHERE status = 'lost' AND lost_reason = 'too far'`); n != 1 {
		t.Fatal("request not lost with its reason")
	}
	if n := count(t, e, `SELECT count(*) FROM request_events WHERE actor = 'u2' AND from_status = 'quoted' AND to_status = 'lost'`); n != 1 {
		t.Fatal("event missing")
	}
}
