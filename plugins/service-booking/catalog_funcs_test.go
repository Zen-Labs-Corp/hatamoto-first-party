package main

import (
	"encoding/json"
	"errors"
	"testing"
)

var testMenu = []menuItem{
	{ID: "svc-root", Slug: "root-colour", Path: "/services/root-colour", Name: "Root colour", Category: "Colour",
		Price: "from 68", Time: "1 h 30", Meta: "patch test needed", Bookable: true},
	{ID: "svc-gloss", Slug: "gloss", Path: "/services/gloss", Name: "Gloss", Category: "Colour", Price: "38", Time: "45 min"},
	{ID: "svc-cut", Slug: "cut", Path: "/services/cut", Name: "Cut and finish", Category: "Cuts", Price: "52 to 64", Bookable: true},
	{ID: "svc-consult", Slug: "consult", Path: "/services/consult", Name: "Consultation", Time: "15 min"},
}

var testTeam = []teamItem{
	{ID: "team-priya", Slug: "priya", Path: "/team/priya", Name: "Priya", Role: "Senior stylist", Specs: "Colour, Curly cuts",
		Days: "Tue to Sat", Photo: "https://img.example/p.jpg", Bookable: true},
	{ID: "team-mia", Slug: "mia", Path: "/team/mia", Name: "Mia"},
}

// prime installs both snapshots and a fake host that counts stray calls.
func prime(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	menuSnap, menuAt, menuOK = testMenu, catalogNow(), true
	teamSnap, teamAt, teamOK = testTeam, catalogNow(), true
	t.Cleanup(invalidateCatalog)
	return h
}

func TestMenuFunc(t *testing.T) {
	h := prime(t)
	for _, c := range []struct{ args, want string }{
		{`["",0,"name"]`, "Root colour"},
		{`["",0,"url"]`, "/services/root-colour"},
		{`["",0,"price"]`, "from 68"},
		{`["",0,"time"]`, "1 h 30"},
		{`["",0,"meta"]`, "patch test needed"},
		{`["",0,"id"]`, "svc-root"},
		{`["",0,"book"]`, "/appointments?service=svc-root"},
		{`["",1,"book"]`, ""},
		{`["",0,"group"]`, "1"},
		{`["",0,"cat"]`, "Colour"},
		{`["",1,"group"]`, ""},
		{`["",1,"cat"]`, ""},
		{`["",2,"group"]`, "1"},
		{`["",2,"cat"]`, "Cuts"},
		{`["",3,"group"]`, "1"},
		{`["",3,"cat"]`, ""},
		{`["",3,"name"]`, "Consultation"},
		{`[null,0,"name"]`, "Root colour"},
		{`["",0,"nope"]`, ""},
	} {
		if got := callFunc(t, funcMenu, c.args); got != c.want {
			t.Errorf("menu%s = %q, want %q", c.args, got, c.want)
		}
	}
	if len(h.calls)+len(h.entityCalls) != 0 {
		t.Error("a primed snapshot made host calls")
	}
}

func TestMenuFuncSelectors(t *testing.T) {
	prime(t)
	for _, c := range []struct{ args, want string }{
		{`["Cuts",0,"name"]`, "Cut and finish"},
		{`["Cuts",0,"group"]`, "1"},
		{`["Cuts",0,"cat"]`, "Cuts"},
		{`["Colour",1,"group"]`, ""},
		{`["Cuts",1,"name"]`, ""},
		{`["Nope",0,"name"]`, ""},
		{`["","svc-root","id"]`, "svc-root"},
		{`["","root-colour","id"]`, "svc-root"},
		{`["","/services/root-colour","id"]`, "svc-root"},
		{`["","services/root-colour","id"]`, "svc-root"},
		{`["Cuts","svc-root","id"]`, "svc-root"},
		{`["","0","id"]`, ""},
		{`["",1.5,"id"]`, ""},
		{`["",-1,"id"]`, ""},
		{`["",10000,"id"]`, ""},
		{`["",4,"id"]`, ""},
		{`["","","id"]`, ""},
	} {
		if got := callFunc(t, funcMenu, c.args); got != c.want {
			t.Errorf("menu%s = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestTeamFunc(t *testing.T) {
	h := prime(t)
	for _, c := range []struct{ args, want string }{
		{`[0,"name"]`, "Priya"},
		{`[0,"url"]`, "/team/priya"},
		{`[0,"role"]`, "Senior stylist"},
		{`[0,"specs"]`, "Colour, Curly cuts"},
		{`[0,"days"]`, "Tue to Sat"},
		{`[0,"photo"]`, "https://img.example/p.jpg"},
		{`[0,"id"]`, "team-priya"},
		{`[0,"book"]`, "/appointments?staff=team-priya"},
		{`[1,"book"]`, ""},
		{`[1,"role"]`, ""},
		{`["team-mia","name"]`, "Mia"},
		{`["priya","book"]`, "/appointments?staff=team-priya"},
		{`["/team/priya","id"]`, "team-priya"},
		{`["team/priya","id"]`, "team-priya"},
		{`["0","id"]`, ""},
		{`[2,"name"]`, ""},
		{`[0,"nope"]`, ""},
	} {
		if got := callFunc(t, funcTeam, c.args); got != c.want {
			t.Errorf("team%s = %q, want %q", c.args, got, c.want)
		}
	}
	if len(h.calls)+len(h.entityCalls) != 0 {
		t.Error("a primed snapshot made host calls")
	}
}

func TestCatalogFuncsRejectBadArgs(t *testing.T) {
	h := prime(t)
	for _, c := range []struct{ fn, args string }{
		{funcMenu, `[]`}, {funcMenu, `["",0]`}, {funcMenu, `["",0,"name","x"]`}, {funcMenu, `["",0,5]`},
		{funcMenu, `[5,0,"name"]`}, {funcMenu, `["",{"a":1},"name"]`}, {funcMenu, `["",null,"name"]`}, {funcMenu, `["",[0],"name"]`},
		{funcTeam, `[]`}, {funcTeam, `[0]`}, {funcTeam, `[0,"name","x"]`}, {funcTeam, `[0,5]`},
		{funcTeam, `[{"a":1},"name"]`}, {funcTeam, `[null,"name"]`}, {funcTeam, `[true,"name"]`},
	} {
		if got := callFunc(t, c.fn, c.args); got != "" {
			t.Errorf("%s%s = %q", c.fn, c.args, got)
		}
	}
	if len(h.calls)+len(h.entityCalls) != 0 {
		t.Error("bad arguments made host calls")
	}
}

func TestCatalogFuncsFailOpen(t *testing.T) {
	h := newFakeHost(t)
	t.Cleanup(invalidateCatalog)
	h.entities = func(string, map[string]any) (string, error) { return `{"items":[],"next_cursor":null}`, nil }
	h.answer = func(call) (string, error) { return "", errors.New("boom") }
	invalidateCatalog()
	if got := callFunc(t, funcMenu, `["",0,"name"]`); got != "" {
		t.Errorf("menu db error = %q", got)
	}
	if got := callFunc(t, funcTeam, `[0,"name"]`); got != "" {
		t.Errorf("team db error = %q", got)
	}
	h.answer = func(call) (string, error) { panic("host blew up") }
	invalidateCatalog()
	if got := callFunc(t, funcMenu, `["",0,"name"]`); got != "" {
		t.Errorf("menu panic = %q", got)
	}
	if got := callFunc(t, funcTeam, `[0,"name"]`); got != "" {
		t.Errorf("team panic = %q", got)
	}
}

// A row resolved once by index and then read by id stays one service even when
// the snapshot behind the index changes between the calls.
func TestFuncsByIDSurviveSnapshotChange(t *testing.T) {
	prime(t)
	menuSnap = []menuItem{testMenu[2], testMenu[0]}
	id := menuFunc(rawArgs(t, "", 0, "id"))
	menuSnap = []menuItem{testMenu[0], testMenu[2]}
	if id != "svc-cut" {
		t.Fatalf("id = %q", id)
	}
	if got := menuFunc2(t, id, "name") + "|" + menuFunc2(t, id, "price") + "|" + menuFunc2(t, id, "url"); got != "Cut and finish|52 to 64|/services/cut" {
		t.Errorf("row = %q", got)
	}
	teamSnap = []teamItem{testTeam[1], testTeam[0]}
	tid := teamFunc(rawArgs(t, 0, "id"))
	teamSnap = []teamItem{testTeam[0], testTeam[1]}
	if got := teamFunc(rawArgs(t, tid, "name")); got != "Mia" {
		t.Errorf("team by id = %q", got)
	}
}

func rawArgs(t *testing.T, args ...any) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, len(args))
	for i, a := range args {
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = b
	}
	return out
}

func menuFunc2(t *testing.T, id, field string) string {
	t.Helper()
	got := menuFunc(rawArgs(t, "", id, field))
	return got
}
