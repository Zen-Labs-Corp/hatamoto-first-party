package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// shop is the part of the database the pre-arrival claim reads and writes.
type shop struct {
	bookings []*shopBooking
	queue    []int64 // ref ids of queued checkin_invite rows
}

type shopBooking struct {
	id              int64
	status, checkIn string
	ck              string // "" = no stay_checkin row
	sent            bool   // prearrival_sent_at is set
	secret, email   string
}

func newShop(h *checkinHost, bs ...*shopBooking) *shop {
	sh := &shop{bookings: bs}
	h.db = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_meta"):
			return `"` + testKeyHex + `"`, nil
		case strings.Contains(c.sql, "INSERT INTO stay_mail_queue") && strings.Contains(c.sql, "checkin_invite"):
			today, until := c.args[0].(string), c.args[1].(string)
			var out []int64
			n := 0
			for _, b := range sh.bookings {
				due := b.status == "confirmed" && b.checkIn >= today && b.checkIn <= until &&
					(b.ck == "" || (b.ck != ckDone && !b.sent))
				if due && n < 50 {
					n++
					b.sent = true
					if b.ck == "" {
						b.ck = ckNone
					}
					sh.queue = append(sh.queue, b.id)
					out = append(out, b.id)
				}
			}
			j, _ := json.Marshal(out)
			return string(j), nil
		case strings.Contains(c.sql, "stay_holds h") && strings.Contains(c.sql, "b.id = $1"):
			for _, b := range sh.bookings {
				if b.id == c.args[0].(int64) {
					return `{"id":` + itoa(b.id) + `,"code":"CA-4K7Q","secret":"` + b.secret + `","status":"` + b.status + `","room_type_id":"double",
"check_in":"` + b.checkIn + `","check_out":"2027-06-15","guest_name":"Marta Lindqvist","guest_email":"` + b.email + `","adults":2,
"site_origin":"https://casa-albero.example","arrival_time":"","currency":"EUR"}`, nil
				}
			}
		}
		return "null", nil
	}
	return sh
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func inviteBooking(id int64, status, checkIn string) *shopBooking {
	return &shopBooking{id: id, status: status, checkIn: checkIn, secret: testSecret, email: "marta@example.com"}
}

func TestCheckinPrearrivalQueuesOnce(t *testing.T) {
	h := newCheckinHost(t)
	h.settings = `{"checkin_preset":"basic","checkin_days_before":3}`
	atDay(t, 2027, 6, 10)
	sh := newShop(h, inviteBooking(1, "confirmed", "2027-06-12"), inviteBooking(2, "confirmed", "2027-06-13"),
		inviteBooking(3, "cancelled", "2027-06-12"), inviteBooking(4, "confirmed", "2027-06-20"), inviteBooking(5, "held", "2027-06-12"))
	sh.bookings = append(sh.bookings[:4], inviteBooking(6, "confirmed", "2027-06-12"))
	sh.bookings[4].ck = ckDone
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	if len(sh.queue) != 2 || sh.queue[0] != 1 || sh.queue[1] != 2 {
		t.Errorf("queued %v: want bookings 1 and 2 (3 cancelled, 4 outside the window, 6 done)", sh.queue)
	}
	if err := queuePrearrival(); err != nil || len(sh.queue) != 2 {
		t.Errorf("second run queued again: %v %v", sh.queue, err)
	}
}

func TestCheckinPrearrivalOffMakesNoDBCall(t *testing.T) {
	h := newCheckinHost(t)
	h.settings = `{"checkin_preset":"basic","checkin_days_before":0}`
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	if len(h.callsOf(sdk.FnDBQuery))+len(h.callsOf(sdk.FnDBExec)) != 0 {
		t.Error("a db call with the email off")
	}
	h.settings = `{"checkin_preset":"off","checkin_days_before":3}`
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	if len(h.callsOf(sdk.FnDBQuery))+len(h.callsOf(sdk.FnDBExec)) != 0 {
		t.Error("a db call with the registration form off")
	}
	h.settings = `bad json`
	if err := queuePrearrival(); err != nil || len(h.calls) != 0 {
		t.Errorf("host trouble: %v, %d calls", err, len(h.calls))
	}
}

func TestCheckinPrearrivalStatementShape(t *testing.T) {
	h := newCheckinHost(t)
	h.settings = `{"checkin_preset":"basic","checkin_days_before":5}`
	atDay(t, 2027, 6, 10)
	newShop(h)
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	qs := h.callsOf(sdk.FnDBQuery)
	if len(qs) != 1 {
		t.Fatalf("%d queries", len(qs))
	}
	c := qs[0]
	if c.args[0] != "2027-06-10" || c.args[1] != "2027-06-15" || c.args[2] != "2027-06-10T09:00:00Z" {
		t.Errorf("args %v", c.args)
	}
	assertGuardWords(t, c.sql)
	if !strings.Contains(c.sql, "prearrival_sent_at IS NULL") || !strings.Contains(c.sql, "'checkin_invite'") {
		t.Error("the claim does not guard on prearrival_sent_at")
	}
}

func TestCheckinPrearrivalMailLinkVerifies(t *testing.T) {
	h := newCheckinHost(t)
	h.settings = `{"hotel_name":"Casa Albero","phone":"+34 956 000 000"}`
	atDay(t, 2027, 6, 10)
	newShop(h, inviteBooking(7, "confirmed", "2027-06-12"))
	m, ok, err := compose(mailCheckinInvite, 7, "")
	if !ok || err != nil {
		t.Fatalf("compose: %v %v", ok, err)
	}
	if m.To != "marta@example.com" || m.Subject != "Check in online for your stay at Casa Albero" {
		t.Errorf("to %q subject %q", m.To, m.Subject)
	}
	for _, want := range []string{"Hi Marta, you arrive on Saturday 12 June.", "CA-4K7Q", "Courtyard Double", "https://casa-albero.example/check-in?t="} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q", want)
		}
	}
	i := strings.Index(m.Text, "t=")
	tok := strings.Fields(m.Text[i+2:])[0]
	if _, ok := verifyToken(testKeyBytes(), kindCheckin, tok); !ok {
		t.Errorf("link token %q does not verify as checkin", tok)
	}
	if _, ok := verifyToken(testKeyBytes(), kindBooking, tok); ok {
		t.Error("link token also verifies as a booking token")
	}
	if strings.Contains(m.Subject, tok) {
		t.Error("the token is in the subject")
	}
}

func TestCheckinPrearrivalNoLeakMail(t *testing.T) {
	h := newCheckinHost(t)
	atDay(t, 2027, 6, 10)
	newShop(h, inviteBooking(7, "confirmed", "2027-06-12"))
	m, ok, _ := compose(mailCheckinInvite, 7, "")
	if !ok {
		t.Fatal("no mail")
	}
	for _, secret := range []string{secretDoc, secretAddr, "passport", "document"} {
		if strings.Contains(m.Subject+m.Text+m.HTML, secret) {
			t.Errorf("mail holds %q", secret)
		}
	}
}

func TestCheckinPrearrivalComposeRefusals(t *testing.T) {
	h := newCheckinHost(t)
	atDay(t, 2027, 6, 10)
	for _, status := range []string{"cancelled", "held", "arrived", "expired"} {
		newShop(h, inviteBooking(7, status, "2027-06-12"))
		if _, ok, _ := compose(mailCheckinInvite, 7, ""); ok {
			t.Errorf("a mail for a %s booking", status)
		}
	}
	b := inviteBooking(7, "confirmed", "2027-06-12")
	b.email = "not an email"
	newShop(h, b)
	if _, ok, _ := compose(mailCheckinInvite, 7, ""); ok {
		t.Error("a mail without a valid address")
	}
}

func TestCheckinPrearrivalCronOrder(t *testing.T) {
	h := newCheckinHost(t)
	h.settings = `{"checkin_preset":"basic"}`
	atDay(t, 2027, 6, 10)
	sh := newShop(h, inviteBooking(7, "confirmed", "2027-06-12"))
	var order []string
	inner := h.db
	h.db = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "stay_bookings SET status = 'expired'"):
			order = append(order, "held")
			return `[]`, nil
		case strings.Contains(c.sql, "INSERT INTO stay_mail_queue") && strings.Contains(c.sql, "checkin_invite"):
			order = append(order, "prearrival")
		case strings.Contains(c.sql, "FROM stay_mail_queue WHERE next_at"):
			order = append(order, "drain")
			return `null`, nil
		}
		return inner(c)
	}
	mailCron(8 * time.Second)
	if strings.Join(order, " ") != "held prearrival drain" || len(sh.queue) != 1 {
		t.Errorf("order %v queued %v", order, sh.queue)
	}
}

// A saved pre-arrival text rewords the invitation; {link} is the check-in
// link (the guest's token opens check-in only), not the manage link.
func TestCheckinPrearrivalUsesSavedText(t *testing.T) {
	h := newCheckinHost(t)
	atDay(t, 2027, 6, 10)
	newShop(h, inviteBooking(7, "confirmed", "2027-06-12"))
	inner := h.db
	h.db = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_email_templates WHERE kind = $1") && c.args[0] == "pre_arrival" {
			return `{"subject":"Check in, {guest} {code}","body":"Online: {link}"}`, nil
		}
		return inner(c)
	}
	m, ok, _ := compose(mailCheckinInvite, 7, "")
	if !ok {
		t.Fatal("no mail")
	}
	if !strings.HasPrefix(m.Subject, "Check in, ") {
		t.Errorf("subject = %q", m.Subject)
	}
	if !strings.Contains(m.Text, "Online: ") || !strings.Contains(m.Text, pathCheckIn+"?"+qToken+"=") || strings.Contains(m.Text, pathManage) {
		t.Errorf("text = %q", m.Text)
	}
}

func TestCheckinInviteRoomRowWording(t *testing.T) {
	flowHost(t)
	b := &bookingView{Code: "AB-2345", Status: "confirmed", Secret: detailSecret, SiteOrigin: "https://casa-albero.example",
		CheckIn: "2027-06-12", CheckOut: "2027-06-15"}
	cases := []struct {
		name string
		f    roomFact
		want [2]string
	}{
		{"room", roomFact{ID: "r1", Name: "Double", Kind: kindRoom}, [2]string{"Room", "Double"}},
		{"home", roomFact{ID: "h1", Name: "Larch Cabin", Kind: kindHome}, [2]string{"Home", "Larch Cabin"}},
	}
	for _, c := range cases {
		doc, ok := checkinInviteDoc(b, flowSettings{}, c.f)
		if !ok || doc.Rows[1] != c.want {
			t.Errorf("%s: %v %+v", c.name, ok, doc.Rows)
		}
	}
	if doc, _ := checkinInviteDoc(b, flowSettings{}, roomFact{}); len(doc.Rows) != 2 {
		t.Errorf("unknown entry: %+v", doc.Rows)
	}
}
