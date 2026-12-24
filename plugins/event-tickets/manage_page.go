package main

import (
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const manageLayout = "Mon 2 Jan 2006, 15:04 MST"

// manageView is what every state of the manage page shares: the booking, the
// owner's rule and the words used about it.
type manageView struct {
	tok, hash string
	key       []byte
	m         *managed
	s         settings
	loc       *time.Location
	deadline  time.Time
	open      bool // the guest may still change the booking online
	canMove   bool
	human     bool // the browser marked the navigation as the user's own
	name      string
	when      string
	entry     slotEntry
}

func tryLater() sdk.HTTPResponse {
	return htmlPage(http.StatusServiceUnavailable, pageData{Title: "Try again later", Lines: []string{"Something went wrong on our side. Please try again in a minute."}})
}

// serveManage is the guest's page for one booking, found by its manage token.
// A page cannot hold a form (the route CSP is a sandbox), so every action is a
// link: one hop shows what will happen, the second carries a signed value that
// only works after a short pause and for the action and target it was made
// for. An action runs only on a navigation the browser marks as made by the
// user (Sec-Fetch-User: ?1, human): a mail scanner or prefetch fetching the
// link gets the confirm page and nothing changes.
func serveManage(tok string, q map[string][]string, human bool) sdk.HTTPResponse {
	if !manageTokRe.MatchString(tok) {
		return notFound()
	}
	hash := manageHash(tok)
	m, err := readManaged(hash)
	if err != nil {
		return tryLater()
	}
	if m == nil {
		return notFound()
	}
	key, err := hmacSecret()
	if err != nil {
		return tryLater()
	}
	v := &manageView{tok: tok, hash: hash, key: key, m: m, s: loadSettings(), loc: time.UTC, name: "Your booking", human: human}
	v.open = v.s.CancelOn && !m.Starts.IsZero() && now().Before(m.Starts.Add(-time.Duration(v.s.CancelHours)*time.Hour))
	v.canMove = v.open && m.SlotID != 0 && !m.Whole
	v.readFacts()
	if !m.Starts.IsZero() {
		v.deadline = m.Starts.Add(-time.Duration(v.s.CancelHours) * time.Hour)
	}
	switch {
	case first(q["cancel"]) != "":
		return v.actCancel(first(q["cancel"]))
	case first(q["move"]) != "":
		return v.actMove(first(q["move"]), first(q["t"]))
	case first(q["do"]) == "cancel":
		return v.confirmCancel()
	case first(q["do"]) == "move":
		return v.moveChoice(first(q["slot"]))
	}
	return v.overview()
}

// readFacts fills the name, time and zone of the booking. A host error leaves
// the generic name and no time; the page still works.
func (v *manageView) readFacts() {
	if v.m.SlotID != 0 {
		b, ok, err := readSlotBooking(v.m.EventID, v.m.SlotID, v.s.SiteURL)
		if err != nil || !ok {
			return
		}
		v.entry = b.Entry
		v.loc = slotZone(b.Facts, b.Entry)
		v.when = b.When
		if b.Found && b.Entry.Name != "" {
			v.name = plainText(b.Entry.Name, false)
		}
		return
	}
	e, err := eventFacts(v.m.EventID, v.s)
	if err != nil {
		return
	}
	if e.Name != "" {
		v.name = plainText(e.Name, false)
	}
	if !e.Start.IsZero() {
		v.when = whenText(e)
		v.loc = e.Start.Location()
	}
}

func (v *manageView) deadlineText() string { return v.deadline.In(v.loc).Format(manageLayout) }

func (v *manageView) contactLine() []string {
	if v.s.ContactLine == "" {
		return nil
	}
	return []string{"Too late to change online? Call or message us: " + v.s.ContactLine}
}

// facts lists what the guest booked. It never shows the token, an email or the
// order number.
func (v *manageView) facts() []pageFact {
	f := []pageFact{{"Booking", groupCode(v.m.Tickets[0].Code)}, {"What", v.name}}
	if v.when != "" {
		f = append(f, pageFact{"When", v.when})
	}
	party := strconv.Itoa(v.m.Count) + " tickets"
	if v.m.Count == 1 {
		party = "1 ticket"
	}
	f = append(f, pageFact{"Party", party})
	if v.m.Total > 0 {
		f = append(f, pageFact{"Paid", formatMoney(v.m.Total, v.m.Currency)})
	}
	return f
}

func (v *manageView) ticketLinks() []pageLink {
	var links []pageLink
	for _, t := range v.m.Tickets {
		links = append(links, pageLink{ticketPath(signCode(v.key, kindTicket, t.Code)), "Ticket (" + plainText(t.TypeName, false) + ")"})
	}
	return links
}

// moneyLine is what cancelling means for the money.
func (v *manageView) moneyLine() string {
	until := "Free until " + v.deadlineText() + "."
	amount := v.m.Total - v.m.Refunded
	switch {
	case v.s.CancelRefund == "full" && amount > 0:
		return until + " You get " + formatMoney(amount, v.m.Currency) + " back on the card you paid with, usually within 5 to 10 days."
	case v.m.Total > 0:
		return "Cancel: your places go to someone else. This booking is not refunded."
	}
	return until
}

// closedLines says why the guest cannot change the booking online.
func (v *manageView) closedLines() []string {
	line := "Changes are not offered online for this booking."
	if v.s.CancelOn && !v.m.Starts.IsZero() {
		line = "Online changes closed on " + v.deadlineText() + " (" + strconv.Itoa(v.s.CancelHours) + " hours before the start)."
	}
	return append([]string{line}, v.contactLine()...)
}

// closed is the answer to an action or a confirm when the window is shut.
func (v *manageView) closed() sdk.HTTPResponse {
	return htmlPage(http.StatusConflict, pageData{Title: "Changes are closed", Lines: v.closedLines(), Facts: v.facts(), Links: v.ticketLinks()})
}

// contactBlock is the last thing on an open page: how to reach the owner.
func (v *manageView) contactBlock() []pageBlock {
	if lines := v.contactLine(); lines != nil {
		return []pageBlock{{Lines: lines}}
	}
	return nil
}

func (v *manageView) overview() sdk.HTTPResponse {
	p := pageData{Title: "Your booking", Facts: v.facts()}
	if !v.open {
		p.Lines = v.closedLines()
		p.Links = v.ticketLinks()
		return htmlPage(http.StatusOK, p)
	}
	if v.canMove {
		p.Blocks = append(p.Blocks, pageBlock{
			Title: "Change date",
			Lines: []string{"Move to another time of this tour with room for " + strconv.Itoa(v.m.Count) + "."},
			Links: []pageLink{{managePath(v.tok) + "?do=move", "Pick a new time"}},
		})
	}
	cancel := "Cancel this booking"
	if v.s.CancelRefund == "full" && v.m.Total-v.m.Refunded > 0 {
		cancel = "Cancel and refund"
	}
	p.Blocks = append(p.Blocks, pageBlock{Title: "Cancel", Lines: []string{v.moneyLine()}, Links: []pageLink{{managePath(v.tok) + "?do=cancel", cancel}}})
	p.Blocks = append(p.Blocks, pageBlock{Links: v.ticketLinks()})
	p.Blocks = append(p.Blocks, v.contactBlock()...)
	return htmlPage(http.StatusOK, p)
}

// conflict is a 409 page with a way back to the booking.
func (v *manageView) conflict(title string, lines ...string) sdk.HTTPResponse {
	return htmlPage(http.StatusConflict, pageData{Title: title, Lines: lines, Links: []pageLink{{managePath(v.tok), "Back to your booking"}}})
}

// confirmHint is for a browser that never sends the click marker the action
// needs: it gets this page again, and would not know why.
const confirmHint = "If this page comes back after you confirm, your browser cannot confirm it here; use the contact details below."

func (v *manageView) confirmCancel() sdk.HTTPResponse {
	if !v.open {
		return v.closed()
	}
	sig := manageSig(v.key, "cancel", v.hash, "", now())
	return htmlPage(http.StatusOK, pageData{
		Title:  "Cancel this booking?",
		Facts:  v.facts(),
		Lines:  []string{v.moneyLine(), confirmHint},
		Links:  []pageLink{{managePath(v.tok) + "?cancel=" + sig, "Yes, cancel this booking"}, {managePath(v.tok), "Keep my booking"}},
		Blocks: v.contactBlock(),
	})
}

func (v *manageView) actCancel(sig string) sdk.HTTPResponse {
	_, state := manageSigCheck(v.key, "cancel", v.hash, "", sig)
	switch {
	case state == "bad":
		return notFound()
	case !v.open:
		return v.closed()
	case !v.human:
		return v.confirmCancel()
	case state == "stale":
		return htmlPage(http.StatusOK, pageData{Title: "Confirm again", Lines: []string{"This confirmation is too new or too old. Open it again to cancel."}, Links: []pageLink{{managePath(v.tok) + "?do=cancel", "Confirm again"}}})
	}
	outcome, refunded, _ := guestCancel(v.s, v.m, v.hash[:8])
	switch outcome {
	case cancelDone:
		sendNow(kindBookingCancelled, v.m.ID)
		lines := []string{"We sent you an email about it."}
		switch {
		case refunded > 0:
			lines = append([]string{formatMoney(refunded, v.m.Currency) + " goes back to the card or account you paid with, usually within 5 to 10 days."}, lines...)
		case v.m.Total > 0:
			lines = append([]string{"This booking is not refunded."}, lines...)
		}
		return htmlPage(http.StatusOK, pageData{Title: "Your booking is cancelled", Lines: lines})
	case cancelBusy:
		return v.conflict("Please wait", "This booking is being changed. Reload in a minute.")
	case cancelChanged:
		return v.conflict("Booking changed", "This booking changed. Reload the page.")
	case cancelNoProvider:
		return v.conflict("Cannot refund online", append([]string{"We cannot refund this booking online."}, v.contactLine()...)...)
	}
	return htmlPage(http.StatusServiceUnavailable, pageData{Title: "Try again later", Lines: []string{"The refund did not go through. Try again later."}, Links: []pageLink{{managePath(v.tok), "Back to your booking"}}})
}

// targetWhen tells a time the booking can move to.
func (v *manageView) targetWhen(t moveTime) string {
	when, _ := slotWhen(slotFacts{Starts: t.Starts, Ends: t.Ends}, slotZone(slotFacts{TZ: t.TZ}, v.entry))
	return when
}

// moveChoice lists the times to move to, or asks to confirm one of them.
func (v *manageView) moveChoice(slot string) sdk.HTTPResponse {
	if !v.open {
		return v.closed()
	}
	if !v.canMove {
		return v.conflict("Cannot move online", append([]string{"This booking cannot be moved online."}, v.contactLine()...)...)
	}
	times, err := moveTimes(v.m, v.s.slotWindow())
	if err != nil {
		return tryLater()
	}
	if slot != "" {
		for _, t := range times {
			if strconv.FormatInt(t.ID, 10) != slot {
				continue
			}
			when := v.targetWhen(t)
			sig := manageSig(v.key, "move", v.hash, slot, now())
			return htmlPage(http.StatusOK, pageData{
				Title:  "Move to " + when + "?",
				Lines:  []string{"Your tickets and what you paid stay the same.", confirmHint},
				Links:  []pageLink{{managePath(v.tok) + "?move=" + slot + "&t=" + sig, "Yes, move my booking"}, {managePath(v.tok) + "?do=move", "Choose another time"}},
				Blocks: v.contactBlock(),
			})
		}
	}
	p := pageData{Title: "Choose another time", Links: []pageLink{}}
	if slot != "" {
		p.Lines = append(p.Lines, "That time is no longer available.")
	}
	if len(times) == 0 {
		p.Lines = append(p.Lines, "There is no other time with room for your party.")
	}
	for _, t := range times {
		p.Links = append(p.Links, pageLink{managePath(v.tok) + "?do=move&slot=" + strconv.FormatInt(t.ID, 10), v.targetWhen(t)})
	}
	p.Links = append(p.Links, pageLink{managePath(v.tok), "Keep my booking"})
	return htmlPage(http.StatusOK, p)
}

func (v *manageView) actMove(slot, sig string) sdk.HTTPResponse {
	_, state := manageSigCheck(v.key, "move", v.hash, slot, sig)
	target, perr := strconv.ParseInt(slot, 10, 64)
	if state == "bad" || perr != nil || target < 1 {
		return notFound()
	}
	if target == v.m.SlotID {
		// A replayed link: the booking is already on that time. Nothing is written or sent.
		return htmlPage(http.StatusOK, pageData{Title: "Already moved", Lines: []string{"Your booking is already on that time."}, Links: v.ticketLinks()})
	}
	switch {
	case !v.open:
		return v.closed()
	case !v.canMove:
		return v.conflict("Cannot move online", append([]string{"This booking cannot be moved online."}, v.contactLine()...)...)
	case !v.human:
		return v.moveChoice(slot)
	case state == "stale":
		return htmlPage(http.StatusOK, pageData{Title: "Confirm again", Lines: []string{"This confirmation is too new or too old. Open it again to move."}, Links: []pageLink{{managePath(v.tok) + "?do=move&slot=" + slot, "Confirm again"}}})
	}
	ms, _ := manageSigCheck(v.key, "move", v.hash, slot, sig)
	id := strconv.FormatInt(v.m.ID, 10)
	res, err := moveBooking(v.m.ID, v.m.SlotID, target, v.s.CancelHours, v.s.slotWindow(), "move:"+id+":"+ms,
		"move "+strconv.FormatInt(v.m.SlotID, 10)+" to "+slot+" by "+v.hash[:8])
	switch {
	case err != nil:
		return tryLater()
	case res.Moved:
		sendNow(kindBookingMoved, v.m.ID)
		when := ""
		if b, ok, err := readSlotBooking(v.m.EventID, target, v.s.SiteURL); err == nil && ok {
			when = b.When
		}
		return htmlPage(http.StatusOK, pageData{Title: "Moved to " + when, Lines: []string{"Your tickets stay the same. We sent you an email about it."}, Links: v.ticketLinks()})
	case res.Full:
		return htmlPage(http.StatusConflict, pageData{Title: "No room left", Lines: []string{"There is no longer room on that time. Your booking keeps its time."}, Links: []pageLink{{managePath(v.tok) + "?do=move", "Choose another time"}}})
	case res.Party:
		return v.conflict("Cannot move there", "Your party does not fit that time. Your booking keeps its time.")
	}
	return v.conflict("Cannot move there", append([]string{"That time cannot be booked any more, or the booking cannot be moved now. Your booking keeps its time."}, v.contactLine()...)...)
}
