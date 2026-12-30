package main

import (
	"errors"
	"strings"
	"testing"
)

var testAlert = alertRef{Email: "jo@example.com", Token: tokA, Title: "2+ bed <i>", SearchHref: "/homes?min=1"}

const (
	testManage = "https://shop.example/p/listings/alerts/manage/" + tokA
	testUnsub  = "https://shop.example/p/listings/alerts/unsubscribe/" + tokA
)

func TestAlertMailsEndWithManageAndUnsubscribe(t *testing.T) {
	items := []alertItem{{Card: card{Name: "7 Quay Street", Price: "£310,000", Link: "https://shop.example/q"}, Kind: "drop"}}
	for name, m := range map[string]outMail{
		"confirm": alertConfirmMail("https://shop.example", testAlert),
		"renewal": renewalMail("https://shop.example", testAlert),
		"digest":  digestMail("https://shop.example", testAlert, items, 0),
	} {
		if m.To != "jo@example.com" {
			t.Errorf("%s: to %q", name, m.To)
		}
		for _, want := range []string{"Manage alerts: " + testManage, "Unsubscribe: " + testUnsub} {
			if !strings.Contains(m.Text, want) {
				t.Errorf("%s: text lacks %q", name, want)
			}
		}
		for _, want := range []string{`<a href="` + testManage + `">Manage alerts</a>`, `<a href="` + testUnsub + `">Unsubscribe</a>`} {
			if !strings.Contains(m.HTML, want) {
				t.Errorf("%s: html lacks %q", name, want)
			}
		}
	}
}

func TestAlertConfirmAndRenewalLinks(t *testing.T) {
	link := "https://shop.example/p/listings/alerts/confirm/" + tokA
	c := alertConfirmMail("https://shop.example", testAlert)
	r := renewalMail("https://shop.example", testAlert)
	if c.Subject != "Confirm your email alert" || r.Subject != "Keep your email alert" {
		t.Errorf("subjects %q %q", c.Subject, r.Subject)
	}
	if !strings.Contains(c.Text, link) || !strings.Contains(c.HTML, `href="`+link+`"`) {
		t.Errorf("%q lacks the confirm link", c.Subject)
	}
	manage := "https://shop.example/p/listings/alerts/manage/" + tokA
	if !strings.Contains(r.HTML, `href="`+manage+`"`) {
		t.Error("renewal mail does not link the keep button to the manage view")
	}
	if strings.Contains(r.Text+r.HTML, "alerts/confirm/") {
		t.Error("renewal mail links the confirm route, which a scanner would open")
	}
	if strings.Contains(c.Text+c.HTML+c.Subject, "2+ bed") {
		t.Error("search text in the confirm mail")
	}
}

func TestDigestSubjectsAndCards(t *testing.T) {
	drop := alertItem{Card: card{Name: "7 Quay Street", Price: "£310,000"}, Kind: "drop"}
	n := alertItem{Card: card{Name: "<script>x</script>", Photo: "https://shop.example/p.jpg", Address: "Kingsbridge", Link: "https://shop.example/e"}, Kind: "new"}
	if m := digestMail("https://shop.example", testAlert, []alertItem{drop}, 0); m.Subject != "Price reduced: 7 Quay Street, now £310,000" {
		t.Errorf("subject %q", m.Subject)
	}
	if m := digestMail("https://shop.example", testAlert, []alertItem{n}, 0); m.Subject != "1 new match for your alert" {
		t.Errorf("subject %q", m.Subject)
	}
	m := digestMail("https://shop.example", testAlert, []alertItem{drop, n}, 3)
	if m.Subject != "5 new matches for your alert" {
		t.Errorf("subject %q", m.Subject)
	}
	for _, want := range []string{"Price reduced: 7 Quay Street", "New: <script>x</script>", "and 3 more", "https://shop.example/homes?min=1"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q", want)
		}
	}
	if strings.Contains(m.HTML, "<script>") || !strings.Contains(m.HTML, "&lt;script&gt;") {
		t.Error("entry name not escaped")
	}
	if !strings.Contains(m.HTML, `<a href="https://shop.example/homes?min=1">See all</a>`) {
		t.Errorf("html lacks the more link: %s", m.HTML)
	}
	if strings.Contains(m.HTML, "<img src=\"https://shop.example/p.jpg\"") == false || strings.Contains(strings.ToLower(m.HTML), "pixel") {
		t.Error("photo handling")
	}
	// Without a search page there is no link, only the count.
	a := testAlert
	a.SearchHref = ""
	if m := digestMail("https://shop.example", a, []alertItem{n}, 2); !strings.Contains(m.Text, "and 2 more") || strings.Contains(m.Text, "homes") {
		t.Errorf("text %q", m.Text)
	}
}

func TestRecurringAlertMailsCarryListUnsubscribe(t *testing.T) {
	items := []alertItem{{Card: card{Name: "7 Quay Street"}, Kind: "new"}}
	want := map[string]string{"List-Unsubscribe": "<" + testUnsub + ">", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"}
	for name, m := range map[string]outMail{
		"digest":  digestMail("https://shop.example", testAlert, items, 0),
		"renewal": renewalMail("https://shop.example", testAlert),
		"confirm": alertConfirmMail("https://shop.example", testAlert),
	} {
		if len(m.Headers) != 2 || m.Headers["List-Unsubscribe"] != want["List-Unsubscribe"] || m.Headers["List-Unsubscribe-Post"] != want["List-Unsubscribe-Post"] {
			t.Errorf("%s: headers = %v", name, m.Headers)
		}
	}
	for name, m := range map[string]outMail{
		"http digest":  digestMail("http://shop.example", testAlert, items, 0),
		"http renewal": renewalMail("http://shop.example", testAlert),
		"long origin":  digestMail("https://"+strings.Repeat("a", 900)+".example", testAlert, items, 0),
		"http confirm": alertConfirmMail("http://shop.example", testAlert),
	} {
		if m.Headers != nil {
			t.Errorf("%s: headers = %v", name, m.Headers)
		}
	}
}

func TestSendMailPassesHeadersOnlyWhenSet(t *testing.T) {
	h := newMailHost(t)
	items := []alertItem{{Card: card{Name: "7 Quay Street"}, Kind: "new"}}
	if err := sendMail(digestMail("https://shop.example", testAlert, items, 0)); err != nil {
		t.Fatal(err)
	}
	if err := sendMail(outMail{To: "jo@example.com", Subject: "s", Text: "t", HTML: "<p>t</p>"}); err != nil {
		t.Fatal(err)
	}
	if len(h.sent) != 2 || h.sent[0].Headers["List-Unsubscribe"] != "<"+testUnsub+">" || h.sent[1].Headers != nil {
		t.Fatalf("sent = %+v", h.sent)
	}
}

func TestAlertMailsNameTheSite(t *testing.T) {
	a := testAlert
	a.Site = "Example Homes"
	items := []alertItem{{Card: card{Name: "7 Quay Street"}, Kind: "new"}}
	for subject, m := range map[string]outMail{
		"Confirm your email alert - Example Homes":   alertConfirmMail("https://shop.example", a),
		"Keep your email alert - Example Homes":      renewalMail("https://shop.example", a),
		"1 new match for your alert - Example Homes": digestMail("https://shop.example", a, items, 0),
	} {
		if m.Subject != subject {
			t.Errorf("subject %q, want %q", m.Subject, subject)
		}
		for _, body := range []string{m.Text, m.HTML} {
			if !strings.Contains(body, "Example Homes (https://shop.example)") {
				t.Errorf("%q: body lacks the site and address", subject)
			}
		}
	}
}

func TestSiteName(t *testing.T) {
	h := newFakeHost(t)
	h.siteInfo = "{\"title\":\"  Example\\n Homes \"}"
	if got := siteName("https://shop.example"); got != "Example Homes" {
		t.Errorf("cleaned title = %q", got)
	}
	h.siteInfo = `{"title":""}`
	if got := siteName("https://shop.example"); got != "shop.example" {
		t.Errorf("empty title = %q", got)
	}
	callHost = func(string, any, any) error { return errors.New("down") }
	if got := siteName("https://shop.example"); got != "shop.example" {
		t.Errorf("host error = %q", got)
	}
}

func TestAlertMailsAreHTMLDocuments(t *testing.T) {
	items := []alertItem{{Card: card{Name: "7 Quay Street"}, Kind: "new"}}
	for name, m := range map[string]outMail{
		"confirm": alertConfirmMail("https://shop.example", testAlert),
		"renewal": renewalMail("https://shop.example", testAlert),
		"digest":  digestMail("https://shop.example", testAlert, items, 0),
	} {
		if !strings.HasPrefix(m.HTML, "<!DOCTYPE html>") || !strings.Contains(m.HTML, `<html lang="en">`) {
			t.Errorf("%s: html starts %.60q", name, m.HTML)
		}
		if !strings.Contains(m.HTML, "<title>") || !strings.HasSuffix(m.HTML, "</body></html>") {
			t.Errorf("%s: html lacks title or the closing tags", name)
		}
	}
}
