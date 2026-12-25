package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// guideHomes is a home list: r1 has a house guide, r2 has none.
const guideHomes = `{"items":[
{"id":"r1","slug":"larch-cabin","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","max_adults":2,"house_guide":"<h3>Hot tub</h3><p>Cover it.</p>"}},
{"id":"r2","slug":"pine-house","name":"Pine House","status":"published","attributes":{"stay_kind":"entire_place","max_adults":2}}],"next_cursor":null}`

// stayInfoRows makes the host answer the stay_info existence query.
func stayInfoRows(h *flowHostT, answer string, err error) {
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_info") {
			return answer, err
		}
		return inner(c)
	}
}

func withEntities(h *flowHostT, list string) {
	get := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return get(fn, a)
		}
		return list, nil
	}
}

func TestStayPathAndURL(t *testing.T) {
	if got := stayPath("a b"); got != "/my-stay?t=a+b" {
		t.Errorf("stayPath = %q", got)
	}
	if got := stayURL("https://site.example", "tok"); got != "https://site.example/my-stay?t=tok" {
		t.Errorf("stayURL = %q", got)
	}
}

func TestGuideReady(t *testing.T) {
	h := flowHost(t)
	stayInfoRows(h, "true", nil)
	if guideReady(roomFact{ID: "r1", Kind: kindRoom}) || len(h.statements("stay_info")) != 0 {
		t.Error("a room is never ready and costs no query")
	}
	if !guideReady(roomFact{ID: "r1", Kind: kindHome, Guide: []guidePart{{Title: "x"}}}) || len(h.statements("stay_info")) != 0 {
		t.Error("a home with a guide is ready without a query")
	}
	if !guideReady(roomFact{ID: "r1", Kind: kindHome}) {
		t.Error("a home with stay info is ready")
	}
	stayInfoRows(h, "false", nil)
	if guideReady(roomFact{ID: "r1", Kind: kindHome}) {
		t.Error("a home with nothing is not ready")
	}
	stayInfoRows(h, "", errors.New("down"))
	if guideReady(roomFact{ID: "r1", Kind: kindHome}) {
		t.Error("a host error means no link")
	}
}

func TestConfirmedAndManageStayLink(t *testing.T) {
	want := "/my-stay?t=" + detailToken()
	pages := map[string]func(t *testing.T, h *flowHostT) (string, string){
		"manage": func(t *testing.T, h *flowHostT) (string, string) {
			h.booking = confirmedCell()
			c := managePage(t, h, nil).Blocks[0].Content
			href, _ := c["stay_href"].(string)
			return href, renderSection(t, "stay_manage", c)
		},
		"confirmed": func(t *testing.T, h *flowHostT) (string, string) {
			var b bookingView
			if err := jsonInto(confirmedCell(), &b); err != nil {
				t.Fatal(err)
			}
			c := confirmedContent(loadFlowSettings(), &b, detailToken())
			href, _ := c["stay_href"].(string)
			return href, renderSection(t, "stay_confirmed", c)
		},
	}
	for name, run := range pages {
		t.Run(name+" home with guide", func(t *testing.T) {
			h := flowHost(t)
			h.settings = keysSettings
			withEntities(h, guideHomes)
			href, html := run(t, h)
			if href != want || !strings.Contains(html, `<a href="`+want+`">Your stay and house guide</a>`) {
				t.Errorf("href %q\n%s", href, html)
			}
		})
		t.Run(name+" home with stay info only", func(t *testing.T) {
			h := flowHost(t)
			h.settings = keysSettings
			withEntities(h, strings.Replace(guideHomes, `,"house_guide":"<h3>Hot tub</h3><p>Cover it.</p>"`, "", 1))
			stayInfoRows(h, "true", nil)
			if href, _ := run(t, h); href != want {
				t.Errorf("href %q", href)
			}
		})
		t.Run(name+" home with nothing", func(t *testing.T) {
			h := flowHost(t)
			h.settings = keysSettings
			withEntities(h, strings.Replace(guideHomes, `,"house_guide":"<h3>Hot tub</h3><p>Cover it.</p>"`, "", 1))
			stayInfoRows(h, "false", nil)
			if href, html := run(t, h); href != "" || strings.Contains(html, "house guide") {
				t.Errorf("href %q\n%s", href, html)
			}
		})
		t.Run(name+" room", func(t *testing.T) {
			h := flowHost(t)
			h.settings = keysSettings
			if href, html := run(t, h); href != "" || strings.Contains(html, "house guide") {
				t.Errorf("href %q\n%s", href, html)
			}
			if n := len(h.statements("stay_info")); n != 0 {
				t.Errorf("a room booking queried stay_info %d times", n)
			}
		})
	}
}

func TestConfirmMailStayLink(t *testing.T) {
	mail := func(h *mailHostT) string {
		h.put(4)
		_ = enqueueMail(mailConfirm, 4, "")
		h.drain(t)
		if len(h.sent) != 1 {
			t.Fatalf("%d mails", len(h.sent))
		}
		return h.sent[0].Text
	}
	h := newMailHost(t)
	withEntities(h.flowHostT, guideHomes)
	text := mail(h)
	if !strings.Contains(text, "Your stay and house guide") || !strings.Contains(text, "/my-stay?t="+detailToken()) || !strings.Contains(text, "https://") {
		t.Errorf("home mail has no absolute stay link:\n%s", text)
	}

	h = newMailHost(t)
	withEntities(h.flowHostT, strings.Replace(guideHomes, `,"house_guide":"<h3>Hot tub</h3><p>Cover it.</p>"`, "", 1))
	stayInfoRows(h.flowHostT, "false", nil)
	if text := mail(h); strings.Contains(text, "my-stay") {
		t.Errorf("home without guide has a stay link:\n%s", text)
	}

	h = newMailHost(t)
	before := len(h.statements("stay_info"))
	if text := mail(h); strings.Contains(text, "my-stay") || len(h.statements("stay_info")) != before {
		t.Errorf("room mail:\n%s", text)
	}
}
