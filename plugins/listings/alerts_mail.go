package main

import (
	"html/template"
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const alertLinkBase = "/p/listings/alerts/"

// maxListUnsubscribe is the host's cap on a List-Unsubscribe value.
const maxListUnsubscribe = 900

func manageLink(origin, tok string) string      { return origin + alertLinkBase + "manage/" + tok }
func unsubscribeLink(origin, tok string) string { return origin + alertLinkBase + "unsubscribe/" + tok }

// unsubscribeHeader are the List-Unsubscribe headers of a recurring alert mail:
// the unsubscribe link of the mail body and the RFC 8058 one-click marker, only for an https origin (the host
// refuses anything else, and a refused header would drop the mail).
func unsubscribeHeader(origin string, a alertRef) map[string]string {
	v := "<" + unsubscribeLink(origin, a.Token) + ">"
	if !strings.HasPrefix(origin, "https://") || len(v) > maxListUnsubscribe {
		return nil
	}
	return map[string]string{"List-Unsubscribe": v, "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"}
}

// maxDigestCards is how many entries one digest shows; the rest is a count
// with a link to the search.
const maxDigestCards = 12

// alertRef is what an alert mail needs from a row.
type alertRef struct {
	Email string
	Token string // the mail token, in every link
	Title string
	// SearchHref is the saved search as a site path with its query, "" when the
	// alert has no page to link to.
	SearchHref string
	Site       string // the site name for subject and body
}

// siteName is the site title for alert mails: site.info's title, else the
// host of origin, so a mail always names the site.
func siteName(origin string) string {
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err == nil {
		if n := capRunes(plainText(strings.Join(strings.Fields(info.Title), " "), false), 80); n != "" {
			return n
		}
	}
	if u, err := url.Parse(origin); err == nil && u.Host != "" {
		return u.Host
	}
	return ""
}

// withSite adds the site name to a subject: "<subject> - <site>".
func withSite(subject, site string) string {
	if site == "" {
		return subject
	}
	return subject + " - " + site
}

// siteLine names the site and its address, for the body of every mail.
func siteLine(origin, site string) string {
	if site == "" {
		return origin
	}
	return site + " (" + origin + ")"
}

// alertItem is one entry of a digest. Kind is "new", "drop" or "back".
type alertItem struct {
	Card card
	Kind string
}

var kindWords = map[string]string{"new": "New", "drop": "Price reduced", "back": "Back on the market"}

// siteOrigin is scheme and host of the public site, read from the url the host
// gives the alerts page. "" when the site address is not set: mail links need
// an absolute address, so no alert mail is made then.
func siteOrigin(s settings) string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": s.AlertsPath}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// alertTmpl is the html of every alert mail. html/template escapes every
// value; no image is loaded except an entry photo the entry itself names.
var alertTmpl = template.Must(template.New("alert").Parse(
	`<div><p><strong>{{.Heading}}</strong></p>{{if .Intro}}<p>{{.Intro}}</p>{{end}}` +
		`{{if .ActionLink}}<p><a href="{{.ActionLink}}">{{.Action}}</a></p>{{end}}` +
		`{{range .Items}}<div>{{if .Card.Photo}}<p><img src="{{.Card.Photo}}" alt="{{.Card.Name}}" width="320"></p>{{end}}` +
		`<p>{{.Kind}}: <strong>{{if .Card.Link}}<a href="{{.Card.Link}}">{{.Card.Name}}</a>{{else}}{{.Card.Name}}{{end}}</strong>` +
		`{{if .Card.Price}}<br>{{.Card.Price}}{{end}}{{if .Card.Address}}<br>{{.Card.Address}}{{end}}</p></div>{{end}}` +
		`{{if .More}}<p>{{.More}}{{if .MoreLink}} <a href="{{.MoreLink}}">{{.MoreText}}</a>{{end}}</p>{{end}}` +
		`<hr><p>{{.SiteLine}}</p><p><a href="{{.Manage}}">Manage alerts</a> | <a href="{{.Unsubscribe}}">Unsubscribe</a></p></div>`))

// itemData is an alertItem with the word for its kind.
type itemData struct {
	Card card
	Kind string
}

type alertBodyData struct {
	Heading, Intro, Action, ActionLink string
	Items                              []itemData
	More, MoreText, MoreLink           string
	Manage, Unsubscribe, SiteLine      string
}

// alertBody writes the text and html of one alert mail. Every mail ends with
// the manage and unsubscribe links, which carry the mail token.
func alertBody(origin string, a alertRef, heading, intro, action, actionLink string, items []alertItem, more int) (text, html string) {
	d := alertBodyData{Heading: heading, Intro: intro, Action: action, ActionLink: actionLink, Manage: manageLink(origin, a.Token), Unsubscribe: unsubscribeLink(origin, a.Token),
		SiteLine: "You get this email because you signed up for email alerts on " + siteLine(origin, a.Site) + "."}
	var b strings.Builder
	b.WriteString(heading + "\n\n")
	if intro != "" {
		b.WriteString(intro + "\n\n")
	}
	if actionLink != "" {
		b.WriteString(action + ": " + actionLink + "\n\n")
	}
	for _, it := range items {
		d.Items = append(d.Items, itemData{it.Card, kindWords[it.Kind]})
		b.WriteString(kindWords[it.Kind] + ": " + it.Card.Name + "\n")
		for _, v := range []string{it.Card.Price, it.Card.Address, it.Card.Link} {
			if v != "" {
				b.WriteString(v + "\n")
			}
		}
		b.WriteString("\n")
	}
	if more > 0 {
		d.More = "and " + strconv.Itoa(more) + " more"
		b.WriteString(d.More + "\n")
		if a.SearchHref != "" {
			d.MoreText, d.MoreLink = "See all", origin+a.SearchHref
			b.WriteString(d.MoreLink + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(d.SiteLine + "\n\n")
	b.WriteString("Manage alerts: " + d.Manage + "\nUnsubscribe: " + d.Unsubscribe + "\n")
	return b.String(), render(alertTmpl, d)
}

// alertConfirmMail asks the visitor to confirm an alert. Nothing else is sent
// until the link is followed.
func alertConfirmMail(origin string, a alertRef) outMail {
	// No visitor text: this goes to an address that did not ask for it yet.
	text, html := alertBody(origin, a, "Confirm your email alert",
		"Someone asked for email alerts from "+siteLine(origin, a.Site)+" for this address. If this was not you, ignore this message. Nothing is sent until you confirm.",
		"Confirm", origin+alertLinkBase+"confirm/"+a.Token, nil, 0)
	return outMail{To: a.Email, Subject: withSite("Confirm your email alert", a.Site), Text: text, HTML: html}
}

// renewalMail asks for the yearly confirmation; the alert is deleted when it
// is not confirmed. The link opens the manage view, where keeping is a button
// (a POST), because mail scanners open GET links.
func renewalMail(origin string, a alertRef) outMail {
	text, html := alertBody(origin, a, "Keep your alert: "+a.Title,
		"You have had this alert for a year. Confirm to keep it, or it will be deleted in 14 days.",
		"Keep this alert", origin+alertLinkBase+"manage/"+a.Token, nil, 0)
	return outMail{To: a.Email, Subject: withSite("Keep your alert: "+a.Title, a.Site), Text: text, HTML: html, Headers: unsubscribeHeader(origin, a)}
}

// digestMail lists new matches, price reductions and back-on-market entries.
// more counts the entries left out (over maxDigestCards).
func digestMail(origin string, a alertRef, items []alertItem, more int) outMail {
	n := len(items) + more
	subject := strconv.Itoa(n) + " new matches for your alert"
	if n == 1 {
		subject = "1 new match for your alert"
	}
	if n == 1 && items[0].Kind == "drop" {
		subject = "Price reduced: " + items[0].Card.Name
		if items[0].Card.Price != "" {
			subject += ", now " + items[0].Card.Price
		}
	}
	text, html := alertBody(origin, a, subject, a.Title, "", "", items, more)
	return outMail{To: a.Email, Subject: withSite(subject, a.Site), Text: text, HTML: html, Headers: unsubscribeHeader(origin, a)}
}
