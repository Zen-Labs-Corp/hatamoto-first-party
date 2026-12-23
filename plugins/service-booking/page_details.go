package main

import (
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// detailsProblems are the messages of the step a redirect back to the details
// page asks for.
var detailsProblems = map[string]string{
	stepBirth:   "Please enter your date of birth.",
	stepBadDate: "Please check the date of birth: use a real date that is not in the future.",
	stepFix:     "Please check your name, a valid email address and the policy tick.",
	stepTest:    "We could not find a test for that email. Please pick a time for the test.",
	stepTaken:   "That time was just taken. Please pick another.",
}

// serviceLines are the service lines of a hold, in order.
func serviceLines(items []holdItem) []holdItem {
	var out []holdItem
	for _, it := range items {
		if it.Kind != itemKindTest {
			out = append(out, it)
		}
	}
	return out
}

// summaryText is "Fri 11 Dec, 11:15 to 13:45 with Priya. 120 GBP in total." when
// every line has a price, else "... 150 min in total.". The minutes are the
// span shown, buffers between the services included, as on the slots step.
func summaryText(lines []holdItem, staff string, loc *time.Location, cur string) string {
	if len(lines) == 0 {
		return ""
	}
	start, end := parseUTC(lines[0].StartsAt), parseUTC(lines[len(lines)-1].EndsAt)
	t := start.In(loc).Format("Mon 2 Jan, 15:04") + " to " + end.In(loc).Format("15:04")
	if staff != "" {
		t += " with " + staff
	}
	return t + ". " + totalText(lines, cur)
}

// totalText is the price or the minutes of the lines, "120 GBP in total." or
// "150 min in total.".
func totalText(lines []holdItem, cur string) string {
	start, end := parseUTC(lines[0].StartsAt), parseUTC(lines[len(lines)-1].EndsAt)
	cents, priced := int64(0), true
	for _, it := range lines {
		cents += it.PriceCents
		priced = priced && it.PriceCents > 0
	}
	if priced {
		return plainAmount(cents, cur) + " " + strings.ToUpper(cur) + " in total."
	}
	return minutesText(int(end.Sub(start)/time.Minute)) + " in total."
}

// holdSummary is the summary line of a hold. A visit at the customer's
// address names the day and the arrival window, never the assigned start.
func holdSummary(h *heldVisit, lines []holdItem, loc *time.Location, cur string) string {
	if h.Visit == nil || len(lines) == 0 {
		return summaryText(lines, h.StaffName, loc, cur)
	}
	ws, we := parseUTC(h.Visit.WindowStart), parseUTC(h.Visit.WindowEnd)
	return ws.In(loc).Format("Mon 2 Jan") + ", arrival " + windowText(ws, we, loc) + ". " + totalText(lines, cur)
}

// pageDetails is /appointments/details?t=<hold token>: the held time, the
// test visit when the rule asks for one, and the form. The hold is the source
// of every line; nothing is read from the query but the token and the step.
func pageDetails(p sdk.PageContext, set settings) sdk.PageContext {
	key, err := hmacSecret()
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	secret, ok := verifyToken(key, kindHold, p.Query[qToken])
	if !ok {
		return notice(p, set, "not_found", "", "")
	}
	lk, err := lookupHold(secret)
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	h, b := lk.Hold, lk.Booking
	if b != nil && (b.Status == "confirmed" || b.Status == "arrived" || b.Status == "done" || b.Status == "no_show") {
		return notice(p, set, "confirmed", pathConfirmed+"?t="+signCode(key, kindBooking, secret), "View your booking")
	}
	if b != nil && b.Status == "held" && b.PaymentMode != "none" && h != nil && h.Live {
		return pagePay(p, set, key, secret, h, b)
	}
	if h == nil || !h.Live || (b != nil && b.Status != "held") {
		back := pathSlots
		if h != nil {
			var ids []string
			for _, it := range serviceLines(h.Items) {
				ids = append(ids, it.ServiceID)
			}
			back = slotsHref(ids, "", "", "")
		}
		return notice(p, set, "gone", back, "Choose a time again")
	}
	lines := serviceLines(h.Items)
	if len(lines) == 0 {
		return notice(p, set, "gone", "", "Choose a time again")
	}
	rules, err := loadPayRules(lineServiceIDs(h.Items))
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	paid := planPayment(h.Items, rules, set.DepositPercentDefault).paid()
	c := map[string]any{
		"steps": flowSteps(2, paid), "token": p.Query[qToken], "action": routePrefix + routeDetails,
		"summary": holdSummary(h, lines, set.Loc, set.Currency),
		"submit":  "Confirm booking",
		"policy":  "I agree to the cancellation policy: please change or cancel at least " + strconv.FormatInt(set.CancelWindowHours, 10) + " hours before your visit.",
	}
	if paid { // the pay step carries the policy tick
		c["submit"] = "Continue"
		delete(c, "policy")
	}
	if until := parseUTC(h.ExpiresAt); !until.IsZero() {
		c["held_until"] = "We hold this time until " + until.In(set.Loc).Format("15:04 MST") + "."
	}
	if msg, ok := detailsProblems[p.Query[qStep]]; ok {
		if paid && p.Query[qStep] == stepFix {
			msg = "Please check your name and a valid email address."
		}
		c["problem"] = msg
	}
	if set.AskBirthDate != "off" {
		c["birth"], c["birth_required"] = true, set.AskBirthDate == "required"
	}
	if has, err := anyIntakeForm(lineServiceIDs(h.Items)); err == nil && has {
		c["form_note"] = "Please keep personal details out of the notes. You will get a private form for that."
	}
	test, err := testBlock(h, lines, set)
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	if test != nil {
		c["test"] = test
	}
	for _, it := range h.Items {
		if it.Kind == itemKindTest {
			c["test_held"] = it.Name + ": " + whenText(parseUTC(it.StartsAt), set.Loc)
		}
	}
	return placeBlock(p, "sbk_details", c)
}

// testBlock is the test visit part of the form: the rule, the earliest times
// and the "had one here" answer. nil when no chosen service asks for a test,
// or when the hold already has its test.
func testBlock(h *heldVisit, lines []holdItem, set settings) (map[string]any, error) {
	if len(lines) != len(h.Items) {
		return nil, nil // the test is in the hold already
	}
	ids := make([]string, len(lines))
	for i, it := range lines {
		ids[i] = it.ServiceID
	}
	first := parseUTC(lines[0].StartsAt).In(set.Loc)
	from := time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, set.Loc)
	a, err := readAvailability(ids, 0, from, from.AddDate(0, 0, 2), 0)
	if err != nil {
		return nil, err
	}
	svc := map[string]availService{}
	for _, s := range a.Services {
		svc[s.ID] = s
	}
	n := needsTest(h.Items, svc, set)
	if n == nil {
		return nil, nil
	}
	times, err := testTimes(*n, set)
	if err != nil {
		return nil, err
	}
	name := "test visit"
	list := make([]map[string]any, 0, len(times))
	for _, s := range times {
		name = strings.ToLower(s.Items[0].Name)
		list = append(list, map[string]any{"label": whenText(s.Start, set.Loc), "value": utcText(s.Start)})
	}
	t := map[string]any{
		"rule":  "We need a quick " + name + " at least " + strconv.FormatInt(n.LeadHours, 10) + " hours before this visit. Book the test:",
		"times": list,
		"have":  "I've had one here in the last " + validText(n.ValidDays) + ".",
	}
	if len(list) == 0 {
		t["none"] = "No test times are free in time. Please call us to book."
	}
	return t, nil
}

// validText is how long a test stays valid: months from two on, else days.
func validText(days int64) string {
	if m := days / 30; m >= 2 {
		return strconv.FormatInt(m, 10) + " months"
	}
	return strconv.FormatInt(days, 10) + " days"
}

// intakeFormSQL counts the services of a list ($1, a text array literal) that
// have a form.
const intakeFormSQL = `SELECT jsonb_build_object('n', count(*)) FROM sbk_services WHERE service_id = ANY($1::text[]) AND intake_form <> ''`

// anyIntakeForm reports whether any of the services has a form.
func anyIntakeForm(ids []string) (bool, error) {
	lit, err := textArray(ids)
	if err != nil {
		return false, err
	}
	var out struct {
		N int `json:"n"`
	}
	err = dbJSON(intakeFormSQL, &out, lit)
	return out.N > 0, err
}
