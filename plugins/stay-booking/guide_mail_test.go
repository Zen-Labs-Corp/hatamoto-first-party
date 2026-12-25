package main

import (
	"strings"
	"testing"
)

// guideBooking is a confirmed booking of a home, arriving 19 June 2027.
func guideBooking() *bookingView {
	return &bookingView{Code: "AB-2345", Status: "confirmed", Secret: detailSecret, SiteOrigin: siteURL, GuestName: "Ana Lopez",
		CheckIn: "2027-06-19", CheckOut: "2027-06-22", Adults: 2, RoomTypeID: "r1"}
}

func TestGuideReadyDocLinks(t *testing.T) {
	home := roomFact{ID: "r1", Name: "Larch Cabin", Kind: kindHome}
	h := flowHost(t)
	h.settings = checkinOnSettings
	s := loadFlowSettings()

	doc, ok := guideReadyDoc(guideBooking(), s, home)
	if !ok || doc.Subject != "Your stay at Larch Cabin" {
		t.Fatalf("doc = %+v, %v", doc, ok)
	}
	if len(doc.Links) != 2 || doc.Links[0] != [2]string{"Your stay and house guide", siteURL + "/my-stay?t=" + detailToken()} ||
		doc.Links[1][0] != "Check in online" || !strings.HasPrefix(doc.Links[1][1], siteURL+"/check-in?t=") {
		t.Errorf("links = %v", doc.Links)
	}
	if strings.Contains(doc.Links[1][1], detailToken()) {
		t.Error("the check-in link carries the booking token")
	}
	if got := strings.Join(doc.Lead, " "); !strings.Contains(got, "Hi Ana, you arrive on Saturday 19 June.") {
		t.Errorf("lead = %q", got)
	}

	h.settings = keysSettings // check-in off: only the stay link
	if doc, ok := guideReadyDoc(guideBooking(), loadFlowSettings(), home); !ok || len(doc.Links) != 1 {
		t.Errorf("check-in off: %+v, %v", doc.Links, ok)
	}
}

// The email carries links only, never a stay info value.
func TestGuideReadyDocHasNoStayInfo(t *testing.T) {
	h := newStayHost(t)
	h.settings = checkinOnSettings
	doc, ok := guideReadyDoc(guideBooking(), loadFlowSettings(), roomFact{ID: "h1", Name: "Larch Cabin", Kind: kindHome})
	if !ok {
		t.Fatal("no doc")
	}
	out, _, _ := doc.out()
	for _, v := range []string{stayTestAddress, stayTestWifi, stayTestWifiPW, stayTestSpaced, "4819", "Turn left"} {
		if strings.Contains(out.Text, v) || strings.Contains(out.HTML, v) {
			t.Errorf("mail carries %q", v)
		}
	}
	if n := len(h.statements("stay_info")); n != 0 {
		t.Errorf("the mail read stay info %d times", n)
	}
}

func TestGuideReadyDocOnlyForConfirmed(t *testing.T) {
	flowHost(t)
	for _, status := range []string{"cancelled", "held", "attention", "expired", "arrived"} {
		b := guideBooking()
		b.Status = status
		if _, ok := guideReadyDoc(b, flowSettings{}, roomFact{ID: "r1", Kind: kindHome}); ok {
			t.Errorf("%s booking got a guide email", status)
		}
	}
}

func TestComposeGuideReady(t *testing.T) {
	h := newMailHost(t)
	withEntities(h.flowHostT, guideHomes)
	h.put(4)
	_ = enqueueMail(mailGuideReady, 4, "")
	h.drain(t)
	if len(h.sent) != 1 || !strings.Contains(h.sent[0].Text, "/my-stay?t="+detailToken()) || h.sent[0].Subject != "Your stay at Larch Cabin" {
		t.Fatalf("sent %+v", h.sent)
	}

	// A saved text rewords it; {link} is the stay link.
	h = newMailHost(t)
	withEntities(h.flowHostT, guideHomes)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_email_templates WHERE kind = $1") && c.args[0] == "guide_ready" {
			return `{"subject":"Welcome {guest}","body":"Everything for your stay: {link}"}`, nil
		}
		return inner(c)
	}
	h.put(4)
	_ = enqueueMail(mailGuideReady, 4, "")
	h.drain(t)
	if len(h.sent) != 1 || h.sent[0].Subject != "Welcome Ana Lopez" || !strings.Contains(h.sent[0].Text, "Everything for your stay: "+siteURL+"/my-stay?t=") {
		t.Errorf("custom text: %+v", h.sent)
	}
}

func TestInviteCarriesStayLinkForHomes(t *testing.T) {
	h := flowHost(t)
	h.settings = checkinOnSettings
	withEntities(h, guideHomes)
	home := roomFact{ID: "r1", Name: "Larch Cabin", Kind: kindHome, Guide: []guidePart{{Title: "Hot tub"}}}
	doc, ok := checkinInviteDoc(guideBooking(), loadFlowSettings(), home)
	if !ok || len(doc.Links) != 2 || doc.Links[0][0] != "Check in online" || doc.Links[1] != [2]string{"Your stay and house guide", siteURL + "/my-stay?t=" + detailToken()} {
		t.Errorf("home invite links = %v", doc.Links)
	}
	doc, _ = checkinInviteDoc(guideBooking(), loadFlowSettings(), roomFact{ID: "r1", Name: "Double", Kind: kindRoom})
	if len(doc.Links) != 1 {
		t.Errorf("room invite links = %v", doc.Links)
	}
}

// queueGuideMail on a hotel makes one read and no write; on a home it passes
// the guide-ready ids, the window and the check-in flag.
func TestQueueGuideMailArguments(t *testing.T) {
	h := flowHost(t)
	h.settings = checkinOnSettings
	homes, infoIDs := `[]`, `[]`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case homeTypesSQL:
			return homes, nil
		case stayInfoIDsSQL:
			return infoIDs, nil
		case queueGuideSQL:
			return `null`, nil
		}
		return inner(c)
	}
	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	if got := h.dbCalls(); len(got) != 1 || got[0].sql != homeTypesSQL {
		t.Errorf("hotel calls = %+v", got)
	}

	// r1 has a guide, r2 has stay info only, r3 has nothing.
	h.calls = nil
	homes, infoIDs = `["r1","r2","r3"]`, `["r2"]`
	withEntities(h, strings.Replace(guideHomes, `{"id":"r2"`, `{"id":"r3","slug":"oak","name":"Oak","status":"published","attributes":{"stay_kind":"entire_place"}},
{"id":"r2"`, 1))
	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	q := h.statements("INSERT INTO stay_meta")
	if len(q) != 1 || q[0].sql != queueGuideSQL {
		t.Fatalf("calls = %+v", h.dbCalls())
	}
	a := q[0].args
	if a[0] != "2027-01-01" || a[1] != "2027-01-08" || a[2] != `["r1","r2"]` || a[4] != true {
		t.Errorf("args = %v", a)
	}

	h.settings = keysSettings // check-in off: no claim
	h.calls = nil
	if err := queueGuideMail(); err != nil {
		t.Fatal(err)
	}
	if a := h.statements("INSERT INTO stay_meta")[0].args; a[4] != false {
		t.Errorf("check-in flag with the preset off: %v", a[4])
	}

	// No home is ready: no write.
	homes, infoIDs = `["r3"]`, `[]`
	h.calls = nil
	if err := queueGuideMail(); err != nil || len(h.statements("INSERT INTO stay_meta")) != 0 {
		t.Errorf("not ready: %v, %+v", err, h.dbCalls())
	}
}

func TestMailCronGuideStepRunsBeforeCheckin(t *testing.T) {
	h := newMailHost(t)
	var order []string
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case c.sql == homeTypesSQL:
			order = append(order, "guide")
		case strings.Contains(c.sql, "stay_checkin"):
			order = append(order, "prearrival")
		}
		return inner(c)
	}
	h.settings = strings.Replace(mailSettings, `{`, `{"checkin_preset":"basic",`, 1)
	mailCron(mailBudget)
	if strings.Join(order, " ") != "guide prearrival" {
		t.Errorf("order = %v", order)
	}
}
