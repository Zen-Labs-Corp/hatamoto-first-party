package main

import (
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// runFullCheckin walks the whole guest journey on the fake host: arrival, two
// Spanish guests, the signature, the done page, the QR image, the pre-arrival
// mail and the retention statements.
func runFullCheckin(t *testing.T) *checkinHost {
	t.Helper()
	h, _ := flowHostES(t, 2)
	postCheckin(t, routeCheckinStep, stepForm("arrival", "arrival_time", "18:00", "car_plate", "ABC 123"))
	postCheckin(t, routeCheckinStep, esGuest(1))
	postCheckin(t, routeCheckinStep, esGuest(2, "first_name", "Jonas", "surname", "Berg", "document_no", "QR-4455-0307"))
	postCheckin(t, routeCheckinSign, url.Values{"signed_name": {"Marta Lindqvist"}, "agree": {"1"}})
	for _, path := range []string{pathCheckIn, pathCheckInDone} {
		b := checkinGet(t, h, path, nil)
		renderSection(t, b.Type, b.Content)
	}
	if res, err := serve(qrRequest(tokenOfKind(kindCheckin))); err != nil || res.Status != 200 {
		t.Fatalf("qr: %d %v", res.Status, err)
	}
	if _, _, err := compose(mailCheckinInvite, 42, ""); err != nil {
		t.Fatal(err)
	}
	if err := checkinRetention(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	return h
}

// Nothing the guest typed in a sealed field reaches a host call, a log line
// or a mail, except the sealed text of the guest upsert.
func TestCheckinNoLeak(t *testing.T) {
	h := runFullCheckin(t)
	scanForSecrets(t, h, "INSERT INTO stay_checkin_guests", secretDoc, secretAddr, "QR-4455-0307", "600 000 000", "marta@example.com")
	// The allowed statement carries the sealed text, never the plaintext.
	for _, c := range h.callsOf(sdk.FnDBExec) {
		if !strings.Contains(c.sql, "stay_checkin_guests") {
			continue
		}
		for _, a := range c.args {
			if s, ok := a.(string); ok && (strings.Contains(s, secretDoc) || strings.Contains(s, secretAddr)) {
				t.Errorf("guest upsert holds plaintext: %q", s)
			}
		}
	}
	for _, m := range h.mails {
		for _, v := range m {
			if s, ok := v.(string); ok && (strings.Contains(s, secretDoc) || strings.Contains(s, secretAddr)) {
				t.Error("a mail holds a sealed value")
			}
		}
	}
}

func TestCheckinNoLeakMail(t *testing.T) {
	h := newCheckinHost(t)
	atDay(t, 2027, 6, 10)
	newShop(h, inviteBooking(7, "confirmed", "2027-06-12"))
	m, ok, _ := compose(mailCheckinInvite, 7, "")
	if !ok {
		t.Fatal("no mail")
	}
	for _, secret := range []string{secretDoc, secretAddr, "passport", "document number"} {
		if strings.Contains(strings.ToLower(m.Subject+m.Text+m.HTML), strings.ToLower(secret)) {
			t.Errorf("mail holds %q", secret)
		}
	}
}

// The guest side never opens sealed data: only the desk routes do.
func TestCheckinGuestNeverOpens(t *testing.T) {
	h := runFullCheckin(t)
	if n := len(h.callsOf(sdk.FnDataOpen)); n != 0 {
		t.Errorf("%d data.open calls on the guest side", n)
	}
	if len(h.opened) != 0 {
		t.Errorf("opened %v", h.opened)
	}
}

// Every seal and open uses a context of the row's own booking and guest.
func TestCheckinSealContext(t *testing.T) {
	h := cardHost(t, nil)
	serve(adminReq("GET", routeAdminCheckinCard, "owner", "42", nil))
	serve(adminReq("POST", routeAdminCheckinReveal, "owner", "42", nil))
	flow := runFullCheckin(t)
	re := regexp.MustCompile(`^checkin:[0-9]+:[0-9]+$`)
	ctxs := append(append([]string{}, h.opened...), flow.opened...)
	for _, c := range append(flow.callsOf(sdk.FnDataSeal), h.callsOf(sdk.FnDataSeal)...) {
		ctxs = append(ctxs, c.args[0].(sdk.DataSealArgs).Context)
	}
	if len(ctxs) < 4 {
		t.Fatalf("contexts %v", ctxs)
	}
	for _, c := range ctxs {
		if !re.MatchString(c) || !sdk.ValidSealContext(c) {
			t.Errorf("context %q", c)
		}
	}
	if got := strings.Join(h.opened, " "); got != "checkin:42:1 checkin:42:2 checkin:42:1 checkin:42:2" {
		t.Errorf("desk contexts %q", got)
	}
}

// TestCheckinManifest pins the check-in surface of plugin.json against the
// route constants and the source that serves them.
func TestCheckinManifest(t *testing.T) {
	m := loadManifest(t)
	if !strings.Contains(strings.Join(m.Permissions, " "), "data.seal") {
		t.Error("data.seal is not requested")
	}
	if strings.Contains(strings.Join(m.Permissions, " "), "site.scripts") {
		t.Error("site.scripts must not be requested")
	}
	for _, p := range []string{"/book", "/book/details", "/book/confirmed", "/my-booking", "/check-in", "/check-in/done"} {
		found := false
		for _, q := range m.PagePaths {
			found = found || q == p
		}
		if !found {
			t.Errorf("page_paths lacks %s", p)
		}
	}
	src := readFile(t, "routes.go") + readFile(t, "routes_public.go")
	for _, c := range []string{routeCheckinStep, routeCheckinSign, routeCheckinQR, routeAdminCheckinList, routeAdminCheckinCard, routeAdminCheckinReveal, routeAdminCheckinCSV} {
		if !strings.Contains(src, "r.Pattern == "+routeName(c)) && !strings.Contains(src, "case "+routeName(c)) {
			t.Errorf("no serve branch for %s", c)
		}
		found := false
		for _, r := range m.Routes {
			found = found || r.Path == c
		}
		if !found {
			t.Errorf("manifest has no route %s", c)
		}
	}
	if _, err := os.Stat("ui/checkin.js"); err != nil {
		t.Error(err)
	}
}

// routeName is the Go constant that holds a route path, for the source scan.
func routeName(path string) string {
	return map[string]string{
		routeCheckinStep: "routeCheckinStep", routeCheckinSign: "routeCheckinSign", routeCheckinQR: "routeCheckinQR",
		routeAdminCheckinList: "routeAdminCheckinList", routeAdminCheckinCard: "routeAdminCheckinCard",
		routeAdminCheckinReveal: "routeAdminCheckinReveal", routeAdminCheckinCSV: "routeAdminCheckinCSV",
	}[path]
}

func TestReadmeCheckinLimits(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"check local rules", "we do not file with authorities", "Keep ID details for (days)", "`retention_id_days`", "`data.seal`"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README lacks %q", want)
		}
	}
}
