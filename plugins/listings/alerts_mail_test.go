package main

import (
	"strings"
	"testing"
)

var testAlert = alertRef{Email: "jo@example.com", Token: tokA, Title: "2+ bed <i>", SearchHref: "/homes?min=1"}

const testManage = "https://shop.example/p/listings/alerts/unsubscribe/" + tokA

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
		for _, want := range []string{"Manage alerts: " + testManage, "Unsubscribe: " + testManage} {
			if !strings.Contains(m.Text, want) {
				t.Errorf("%s: text lacks %q", name, want)
			}
		}
		for _, want := range []string{`<a href="` + testManage + `">Manage alerts</a>`, `<a href="` + testManage + `">Unsubscribe</a>`} {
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
	if c.Subject != "Confirm your alert: 2+ bed <i>" || r.Subject != "Keep your alert: 2+ bed <i>" {
		t.Errorf("subjects %q %q", c.Subject, r.Subject)
	}
	for _, m := range []outMail{c, r} {
		if !strings.Contains(m.Text, link) || !strings.Contains(m.HTML, `href="`+link+`"`) {
			t.Errorf("%q lacks the confirm link", m.Subject)
		}
	}
	if strings.Contains(c.HTML, "<i>") || !strings.Contains(c.HTML, "&lt;i&gt;") {
		t.Error("title not escaped in html")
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
