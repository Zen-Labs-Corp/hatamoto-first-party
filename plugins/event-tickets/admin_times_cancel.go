package main

import (
	"bytes"
	"html/template"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

// Cancelling a time is the owner's call. The request marks the time cancelled
// and queues one slot_cancelled mail per guest address in the same statement;
// the refunds follow in the mail cron. A time with a cancelled status takes no
// new holds, as the hold guard needs status = 'open'.

func init() {
	composers["slot_cancelled"] = composeSlotCancelled
}

type cancelTimeBody struct {
	Reason string `json:"reason"`
}

// cancelTimeRes is what the cancel statement reports.
type cancelTimeRes struct {
	Done   bool    `json:"done"`
	Mails  int     `json:"mails"`
	Status *string `json:"status"`
	Left   int     `json:"left"`
}

// serveCancelTime answers POST /admin/times/{id}/cancel. A second submit
// answers 200 with already: true and changes nothing.
func serveCancelTime(r sdk.HTTPRequest, rawID string) sdk.HTTPResponse {
	if r.User == nil || r.User.Role != "owner" {
		return forbidden()
	}
	id, ok := parseID(rawID)
	if !ok {
		return failReply(http.StatusBadRequest, "bad id")
	}
	var b cancelTimeBody
	if msg := decodeBody(r, &b); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	reason, ok := cleanText(b.Reason, 500)
	if !ok {
		return failReply(http.StatusUnprocessableEntity, "give a reason for the guests")
	}
	var res cancelTimeRes
	err := dbJSON(`WITH s AS (UPDATE slots SET status = 'cancelled', cancel_reason = $2 WHERE id = $1 AND status <> 'cancelled' AND ends_at > now() RETURNING id, entity_id),
 m AS (INSERT INTO email_sends (kind, ref_id, event_id, order_id, email_hash, code)
    SELECT DISTINCT ON (lower(o.email)) 'slot_cancelled', s.id, s.entity_id, o.id, `+hashSQL+`, `+codeSQL+`
    FROM s JOIN orders o ON o.slot_id = s.id
    WHERE o.status IN ('paid', 'confirmed') AND o.anonymised_at IS NULL AND o.email <> ''
    ORDER BY lower(o.email), o.id ON CONFLICT DO NOTHING RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM s), 'mails', (SELECT count(*) FROM m),
    'status', (SELECT status FROM slots WHERE id = $1),
    'left', (SELECT count(*) FROM orders WHERE slot_id = $1 AND status IN ('pending', 'paid', 'confirmed')))`, &res, id, reason)
	if err != nil {
		return unavailable()
	}
	switch {
	case res.Done:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "cancelled", "mails": res.Mails, "left": res.Left})
	case res.Status == nil:
		return failReply(http.StatusNotFound, "not found")
	case *res.Status == "cancelled":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "already": true, "left": res.Left})
	}
	return failReply(http.StatusConflict, "this time is over")
}

var slotCancelledTmpl = template.Must(template.New("slotCancelled").Parse(`<p>{{.Greeting}}</p>
{{range .Lines}}<p>{{.}}</p>
{{end}}{{range .Links}}<p>{{.Text}}: <a href="{{.Href}}">{{.Href}}</a></p>
{{end}}{{if .Signature}}<p>{{.Signature}}</p>{{end}}
`))

// composeSlotCancelled builds the mail to a guest of a cancelled time. It is
// transactional: no unsubscribe link and no amount, as an earlier partial
// refund would make one wrong. The queued row is deleted when the time is not
// cancelled (any more).
func composeSlotCancelled(s sendRow) (outMail, bool, error) {
	o, err := readOrderMail(s.OrderID)
	if err != nil || o == nil || o.Anonymised || o.Email == "" {
		return outMail{}, false, err
	}
	f, err := readSlotFacts(s.RefID)
	if err != nil {
		return outMail{}, false, err
	}
	if f == nil || f.Status != "cancelled" {
		return outMail{}, false, dbExec(`DELETE FROM email_sends WHERE id = $1 AND status = 'queued'`, s.ID)
	}
	entry, found, err := readSlotEntry(s.EventID)
	if err != nil {
		return outMail{}, false, err
	}
	set := loadSettings()
	name := plainText(entry.Name, false)
	when, zoneLine := slotWhen(*f, slotZone(*f, entry))
	d := autoData{Greeting: greeting(o.Name), Signature: set.SenderName}
	d.Lines = append(d.Lines, name+" on "+when+" is cancelled.", "Reason: "+plainText(f.Reason, false), zoneLine)
	if o.Total > 0 {
		d.Lines = append(d.Lines, "Any payment for this booking is refunded in full to the card or account you paid with.")
	}
	if link := entryLink(entry, set.SiteURL); found && link != "" {
		d.Links = append(d.Links, pageLink{link, "Pick another time"})
	}
	var buf bytes.Buffer
	if err := slotCancelledTmpl.Execute(&buf, d); err != nil {
		return outMail{}, false, err
	}
	var text strings.Builder
	text.WriteString(d.Greeting + "\n\n")
	for _, l := range d.Lines {
		text.WriteString(l + "\n")
	}
	for _, l := range d.Links {
		text.WriteString("\n" + l.Text + ": " + l.Href + "\n")
	}
	if d.Signature != "" {
		text.WriteString("\n" + d.Signature + "\n")
	}
	return outMail{To: o.Email, Subject: "Cancelled: " + name + ", " + when, Text: text.String(), HTML: buf.String()}, true, nil
}

// entryLink is the address of the entry's page: its URL when absolute, else
// the URL on the site's origin; empty when there is no origin.
func entryLink(e slotEntry, siteURL string) string {
	if httpURL(e.URL) {
		return e.URL
	}
	if origin := originOf("", siteURL); origin != "" && strings.HasPrefix(e.URL, "/") {
		return origin + e.URL
	}
	return ""
}
