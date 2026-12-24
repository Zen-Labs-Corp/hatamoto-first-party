package main

import (
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const sqlMailTexts = `SELECT COALESCE(jsonb_object_agg(name, jsonb_build_object('subject', subject, 'intro', intro, 'footer', footer,
  'updated_by', updated_by, 'updated_at', updated_at)), '{}'::jsonb) FROM mail_texts`

const sqlSaveMailText = `INSERT INTO mail_texts (name, subject, intro, footer, updated_by, updated_at) VALUES ($1::text, $2::text, $3::text, $4::text, $5::text, $6::timestamptz)
  ON CONFLICT (name) DO UPDATE SET subject = EXCLUDED.subject, intro = EXCLUDED.intro, footer = EXCLUDED.footer, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at`

const sqlResetMailText = `DELETE FROM mail_texts WHERE name = $1::text`

// emailRow is one stored mail_texts row as the list reads it.
type emailRow struct {
	Subject   string `json:"subject"`
	Intro     string `json:"intro"`
	Footer    string `json:"footer"`
	UpdatedBy string `json:"updated_by"`
	UpdatedAt string `json:"updated_at"`
}

// emailEntry is the listed shape of one email; row is nil when the owner has not edited it.
func emailEntry(i mailInfo, row *emailRow) map[string]any {
	e := map[string]any{"name": i.Name, "label": i.Label, "to": i.To,
		"subject": "", "intro": "", "footer": "", "edited_at": nil, "edited_by": ""}
	if row != nil {
		e["subject"], e["intro"], e["footer"] = row.Subject, row.Intro, row.Footer
		e["edited_at"], e["edited_by"] = row.UpdatedAt, row.UpdatedBy
	}
	return e
}

// serveEmails answers GET /admin/emails: the 14 emails of CONTRACT.md § 29 in order, with the owner's texts.
func serveEmails(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	rows := map[string]emailRow{}
	if err := dbJSON(sqlMailTexts, &rows); err != nil {
		return unavailable()
	}
	list := make([]map[string]any, 0, len(mailInfos))
	for _, i := range mailInfos {
		var row *emailRow
		if v, ok := rows[i.Name]; ok {
			row = &v
		}
		list = append(list, emailEntry(i, row))
	}
	return jsonReply(200, map[string]any{
		"ok": true, "owner_email": f.OwnerEmail,
		"placeholders": []string{"{order}", "{name}", "{shop}"},
		"max":          map[string]int{"subject": maxMailSubject, "intro": maxMailBlock, "footer": maxMailBlock},
		"emails":       list,
	})
}

type emailIn struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	Intro   string `json:"intro"`
	Footer  string `json:"footer"`
}

// serveEmailsPost answers POST /admin/emails: it saves one email's text. Three empty fields delete the row,
// which is the built-in text again.
func serveEmailsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in emailIn
	if decodeBody(r, &in) != "" {
		return failReply(400, "bad request")
	}
	info, ok := mailInfoOf(in.Name)
	if !ok {
		return failReply(400, "Unknown email.")
	}
	// Validate what was typed (clean would turn a line break in the subject into a space), then clean.
	typed := mailText{Subject: strings.TrimSpace(in.Subject), Intro: in.Intro, Footer: in.Footer}
	if errs := typed.validate(); len(errs) > 0 {
		return jsonReply(400, map[string]any{"ok": false, "error": errs[0], "errors": errs})
	}
	t := typed.clean()
	if t == (mailText{}) {
		if err := dbExec(sqlResetMailText, info.Name); err != nil {
			return unavailable()
		}
		return jsonReply(200, map[string]any{"ok": true, "email": emailEntry(info, nil)})
	}
	by, at := capRunes(r.User.ID, 64), stamp(now())
	if err := dbExec(sqlSaveMailText, info.Name, t.Subject, t.Intro, t.Footer, by, at); err != nil {
		return unavailable()
	}
	row := &emailRow{Subject: t.Subject, Intro: t.Intro, Footer: t.Footer, UpdatedBy: by, UpdatedAt: at}
	return jsonReply(200, map[string]any{"ok": true, "email": emailEntry(info, row)})
}

// mailSampleOrder is the fixed order every preview and test send shows: no real data, no database read.
func mailSampleOrder(f flow) *orderView {
	paid := int64(2795)
	return &orderView{
		Number: 1001, Token: strings.Repeat("0", 32), Status: "paid", Method: "delivery", RateName: "Standard delivery",
		Currency: f.Currency, ItemsTotal: 2400, ShippingTotal: 395, Total: 2795, PaidAmount: &paid,
		Name: "Alex Sample", Email: "buyer@example.com",
		ShipName: "Alex Sample", ShipLine1: "1 Sample Street", ShipCity: "Sample Town",
		Pickup: orderPickup{Name: "The shop", Address: "1 Sample Street", Hours: "Mon to Sat 10-5"},
		Lines:  []orderLine{{Pos: 1, Name: "Sample product", VariantLabel: "Blue", Unit: 1200, Qty: 2}},
	}
}

// mailSampleDoc is the mail of the named email on the sample order with the owner's saved text applied. It reads
// only mail_texts and the site address.
func mailSampleDoc(name string, f flow) (mailDoc, error) {
	o := mailSampleOrder(f)
	ref := f.OrderPrefix + strconv.FormatInt(o.Number, 10)
	vars := mailVars{Order: ref, Name: o.Name, Shop: shopLabel(f)}
	var d mailDoc
	switch name {
	case mailOwnerLowStock:
		vars.Order, vars.Name = "", ""
		low := []lowRow{{Product: "sample", Variant: "blue", Left: 2}}
		names := map[string]listedProduct{"sample": {Name: "Sample product", Variants: []variant{{Key: "blue", Label: "Blue"}}}}
		d = lowStockDoc(f, low, names)
	case mailOwnerGiftAlarm:
		vars.Order, vars.Name = "", ""
		d = giftAlarmDoc()
	case mailGiftCardSent:
		vars.Order = ""
		// The sample code is not a card.
		d = giftSentDoc(f, mintedCard{Initial: 5000, Currency: f.Currency, Message: "Enjoy!"}, "K7QM-2XRP-9WDA-4HTE", o.Name)
	case mailGiftCardReceipt:
		at := now().UTC()
		o.SoldCards = []soldCard{{Pos: 1, Initial: 5000, RecipientEmail: "friend@example.com", SendAt: at.Add(24 * time.Hour)}, {Pos: 2, Initial: 2500, SendAt: at}}
		d = giftReceiptDoc(o, ref)
	case mailCheckoutReminder, mailStockAlertConfirm, mailStockAlertBack, mailReviewRequest:
		vars.Order, vars.Name = "", ""
		origin := siteOrigin()
		if origin == "" {
			origin = "https://shop.example"
		}
		switch name {
		case mailCheckoutReminder:
			d = reminderDoc(f, []reminderItem{{Name: "Sample product", VariantLabel: "Blue", Qty: 2}}, origin+"/cart?t=sample", origin+"/unsubscribe?t=sample")
		case mailStockAlertConfirm:
			d = confirmDoc(f, "Sample product (Blue)", origin+"/alert?t=sample")
		case mailReviewRequest:
			d = reviewDoc(f, []reviewLink{{Name: "Sample product", URL: origin + "/products/sample?rate=sample"}}, origin+"/unsubscribe?t=sample")
		default:
			d = backDoc(f, "Sample product (Blue)", origin+"/products/sample", origin+"/unsubscribe?t=sample")
		}
	case mailOrdersLookup:
		vars.Order, vars.Name = "", ""
		origin := siteOrigin()
		if origin == "" {
			origin = "https://shop.example"
		}
		at := now().UTC()
		d = lookupDoc(f, origin, []lookupOrder{
			{Number: 1001, Token: o.Token, CreatedAt: at},
			{Number: 1000, Token: o.Token, CreatedAt: at.Add(-30 * 24 * time.Hour)},
		})
	default:
		if name == mailOrderReady || name == mailOrderCollected {
			o.Method = "pickup"
		}
		if name == mailDownloadReady {
			at := now().UTC()
			o.Method, o.DigitalConsentAt = methodDigital, &at
			o.Downloads = []download{{Pos: 1, MediaID: "sample", MaxUses: f.DownloadLimit, Until: at.Add(time.Duration(f.DownloadDays) * 24 * time.Hour)}}
		}
		w := &withdrawal{RequestedAt: now(), Lines: []withdrawnLine{{Pos: 1, Qty: 2}}}
		detail := ""
		switch name {
		case mailOrderRefunded:
			detail = "1200"
		case mailOwnerDoublePaid:
			detail = "pi_sample"
		}
		d = buildDoc(name, o, f, ref, detail, w, nil)
	}
	t, err := loadMailText(name)
	if err != nil {
		return mailDoc{}, err
	}
	return t.apply(d, vars), nil
}

// serveEmailPreview answers GET /admin/emails/{name}/preview: the subject and the text part of one email on the
// sample order, with the saved text applied.
func serveEmailPreview(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	info, ok := mailInfoOf(r.PathValues["name"])
	if !ok {
		return failReply(404, "not found")
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	d, err := mailSampleDoc(info.Name, f)
	if err != nil {
		return unavailable()
	}
	m, _, err := d.out()
	if err != nil {
		return unavailable()
	}
	return jsonReply(200, map[string]any{"ok": true, "name": info.Name, "to": info.To, "subject": m.Subject, "text": m.Text})
}

const testLimited = "You can send 5 test emails an hour. Try again later."

// serveEmailTest answers POST /admin/emails/{name}/test: it sends the email on the sample order to the owner
// email only, at most 5 an hour. It writes no queue row and no order event.
func serveEmailTest(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	info, ok := mailInfoOf(r.PathValues["name"])
	if !ok {
		return failReply(404, "not found")
	}
	if strings.TrimSpace(r.Body) != "" {
		var none struct{}
		if decodeBody(r, &none) != "" {
			return failReply(400, "bad request")
		}
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	if f.OwnerEmail == "" {
		return failReply(400, "Set the owner email in Settings first.")
	}
	n, err := hitLimit(scopeTest)
	if err != nil {
		return unavailable()
	}
	if n > maxTestMails {
		return failReply(429, testLimited)
	}
	d, err := mailSampleDoc(info.Name, f)
	if err != nil {
		return unavailable()
	}
	d.To, d.Subject = f.OwnerEmail, "Test: "+d.Subject
	m, _, err := d.out()
	if err != nil {
		return unavailable()
	}
	if err := sendMail(m); err != nil {
		logLine("cart test mail failed: " + hostCode(err))
		if hostCode(err) == sdk.ErrRateLimited {
			return failReply(429, testLimited)
		}
		return unavailable()
	}
	return jsonReply(200, map[string]any{"ok": true, "to": f.OwnerEmail})
}
