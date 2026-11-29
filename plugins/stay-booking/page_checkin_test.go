package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// checkinGet runs the page hook for a check-in path with the test booking's
// check-in token (or the one given) and returns the one block it placed.
func checkinGet(t *testing.T, h *checkinHost, path string, query map[string]string) sdk.Block {
	t.Helper()
	q := map[string]string{qToken: tokenOfKind(kindCheckin)}
	for k, v := range query {
		q[k] = v
	}
	out, err := pageFilter(sdk.PageContext{Path: path, Query: q, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	return out.Blocks[0]
}

func TestCheckinPageOtherPathNoHostCall(t *testing.T) {
	h := newCheckinHost(t)
	for _, path := range []string{"/", "/rooms/double", "/check-in/other"} {
		in := sdk.PageContext{Path: path, Blocks: []sdk.Block{{ID: "b1", Type: "text"}}}
		if out, _ := pageFilter(in); len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
			t.Errorf("%s changed: %+v", path, out)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls", len(h.calls))
	}
}

func TestCheckinPageArrival(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(bookingDoc("confirmed"))
	h.settings = `{"hotel_name":"Casa Albero","checkin_preset":"es"}`
	atDay(t, 2027, 6, 10)
	b := checkinGet(t, h, pathCheckIn, nil)
	if b.Type != "stay_checkin_arrival" || b.ID != "ph" {
		t.Fatalf("block %+v", b)
	}
	if b.Content["code"] != "CA-4K7Q" || b.Content["first_name"] != "Marta" || b.Content["arrive_on"] != "Saturday 12 June" {
		t.Errorf("content %+v", b.Content)
	}
	if b.Content["arrival"] != "" {
		t.Errorf("free text arrival time was prefilled: %v", b.Content["arrival"])
	}
	if b.Content["next_label"] != "Next: guest details" {
		t.Errorf("next label %v", b.Content["next_label"])
	}
	html := renderSection(t, b.Type, b.Content)
	for _, want := range []string{`action="/p/stay-booking/checkin/step"`, `name="step" value="arrival"`, `name="arrival_time"`, `maxlength="20"`, `maxlength="500"`, "Hi Marta, you arrive on Saturday 12 June."} {
		if !strings.Contains(html, want) {
			t.Errorf("section lacks %q", want)
		}
	}
}

func TestCheckinPagePresetOffGoesToReview(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(bookingDoc("confirmed"))
	atDay(t, 2027, 6, 10)
	b := checkinGet(t, h, pathCheckIn, nil)
	if b.Content["next_label"] != "Next: review" {
		t.Errorf("label %v", b.Content["next_label"])
	}
}

func TestCheckinPageArrivalBadMessage(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(bookingDoc("confirmed"))
	atDay(t, 2027, 6, 10)
	b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "arrival_bad"})
	if m, _ := b.Content["message"].(string); !strings.Contains(m, "18:00") {
		t.Errorf("message %v", b.Content["message"])
	}
}

// Every way a link can be wrong answers the same neutral notice with nothing
// about the booking in it.
func TestCheckinTokensInvalidPage(t *testing.T) {
	cases := []struct {
		name   string
		status string
		token  string
		day    int
	}{
		{"malformed", "confirmed", "junk", 10},
		{"empty", "confirmed", "", 10},
		{"booking kind", "confirmed", tokenOfKind(kindBooking), 10},
		{"ics kind", "confirmed", tokenOfKind(kindICS), 10},
		{"cancelled", "cancelled", tokenOfKind(kindCheckin), 10},
		{"held", "held", tokenOfKind(kindCheckin), 10},
		{"after checkout", "confirmed", tokenOfKind(kindCheckin), 16},
	}
	for _, path := range []string{pathCheckIn, pathCheckInDone} {
		for _, c := range cases {
			h := newCheckinHost(t)
			h.db = bookingDB(bookingDoc(c.status))
			h.settings = `{"phone":"+39 055 0000","hotel_name":"Casa Albero"}`
			atDay(t, 2027, 6, c.day)
			b := checkinGet(t, h, path, map[string]string{qToken: c.token})
			if b.Type != "stay_notice" || !strings.Contains(b.Content["title"].(string), "not valid") {
				t.Errorf("%s %s: block %+v", path, c.name, b)
				continue
			}
			html := renderSection(t, b.Type, b.Content)
			for _, leak := range []string{"CA-4K7Q", "Marta", "Lindqvist", "Courtyard", "June", "2027", "12", "Casa Albero"} {
				if strings.Contains(html, leak) {
					t.Errorf("%s %s: notice shows %q", path, c.name, leak)
				}
			}
			if !strings.Contains(html, "055 0000") {
				t.Errorf("%s %s: no phone", path, c.name)
			}
		}
	}
}

func TestCheckinPageWorksWithoutStripeKeys(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(bookingDoc("confirmed"))
	h.settings = `{"stripe_secret_key":"","stripe_webhook_secret":""}`
	atDay(t, 2027, 6, 10)
	if b := checkinGet(t, h, pathCheckIn, nil); b.Type != "stay_checkin_arrival" {
		t.Errorf("block %+v", b)
	}
}

func TestCheckinPageDoneStatusShowsDone(t *testing.T) {
	h := newCheckinHost(t)
	h.db = bookingDB(strings.Replace(bookingDoc("confirmed"), `"c":null`, `"c":{"status":"done"}`, 1))
	atDay(t, 2027, 6, 10)
	b := checkinGet(t, h, pathCheckIn, nil)
	if b.Type == "stay_checkin_arrival" || !strings.Contains(b.Content["title"].(string), "checked in") {
		t.Errorf("block %+v", b)
	}
}

func TestCheckinPageFailsOpen(t *testing.T) {
	newCheckinHost(t)
	callHost = func(fn string, args, out any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	in := sdk.PageContext{Path: pathCheckIn, Query: map[string]string{qToken: tokenOfKind(kindCheckin)}, Blocks: []sdk.Block{{ID: "b1", Type: "text"}}}
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "text" {
		t.Errorf("host error: %+v %v", out, err)
	}
	// The booking read fails after the settings answered: no error, the
	// neutral notice.
	h := newCheckinHost(t)
	h.db = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	out, err = pageFilter(in)
	if err != nil || len(out.Blocks) != 2 || out.Blocks[1].Type != "stay_notice" {
		t.Errorf("db error: %+v %v", out, err)
	}
}
