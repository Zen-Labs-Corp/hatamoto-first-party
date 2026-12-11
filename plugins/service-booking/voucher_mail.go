package main

import (
	"net/url"
	"strconv"
)

// voucherMailSQL reads the voucher a mail is about. The secret is read only
// here, to build the link of the printable page. $1 the voucher id.
const voucherMailSQL = `SELECT (SELECT jsonb_build_object('status', status, 'code', code, 'secret', secret, 'currency', currency,
   'amount', amount_cents, 'service_name', service_name, 'buyer_name', buyer_name, 'to_name', to_name, 'to_email', to_email,
   'message', message, 'send_on', send_on, 'expires_on', expires_on)
 FROM sbk_vouchers WHERE id = $1::bigint)`

type voucherMailRow struct {
	Status      string `json:"status"`
	Code        string `json:"code"`
	Secret      string `json:"secret"`
	Currency    string `json:"currency"`
	Amount      int64  `json:"amount"`
	ServiceName string `json:"service_name"`
	BuyerName   string `json:"buyer_name"`
	ToName      string `json:"to_name"`
	ToEmail     string `json:"to_email"`
	Message     string `json:"message"`
	SendOn      string `json:"send_on"`
	ExpiresOn   string `json:"expires_on"`
}

// composeVoucher builds the receipt (to the buyer, when it is paid) or the
// gift mail (to the recipient, on the day) of the voucher in ref, from the
// voucher as it is now. Its ref is the voucher id, not a booking id. Nothing
// is sent for a voucher that is not active (never paid, or void), nor for a
// gift whose voucher has expired.
func composeVoucher(kind, ref, to string, env mailEnv) (outMail, bool, error) {
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil || id <= 0 || to == "" || !validEmail(to) {
		return outMail{}, false, nil
	}
	var v *voucherMailRow
	if err := dbJSON(voucherMailSQL, &v, id); err != nil {
		return outMail{}, false, err
	}
	if v == nil || v.Status != "active" {
		return outMail{}, false, nil
	}
	if kind == mailVoucherGift && v.ExpiresOn < now().In(env.set.Loc).Format(dateLayout) {
		return outMail{}, false, nil
	}
	rows := [][2]string{{"Amount", amountText(v.Amount, v.Currency)}}
	if v.ServiceName != "" {
		rows = append(rows, [2]string{"Treatment", mailText(v.ServiceName)})
	}
	var doc mailDoc
	switch kind {
	case mailVoucherReceipt:
		subject := "Your gift voucher"
		if v.ToName != "" {
			subject += " for " + mailText(v.ToName)
			rows = append(rows, [2]string{"For", mailText(v.ToName)})
		}
		doc = mailDoc{Subject: subject, Lead: []string{"Thank you. Your gift voucher is paid."}, Rows: rows}
		if v.ToEmail != "" {
			doc.After = []string{"We email it to the recipient on " + dayText(v.SendOn) + "."}
		}
	default:
		subject, lead := "A gift voucher", "You have been given a gift voucher."
		if v.BuyerName != "" {
			subject += " from " + mailText(v.BuyerName)
			lead = mailText(v.BuyerName) + " has given you a gift voucher."
		}
		rows = append(rows, [2]string{"Code", v.Code})
		doc = mailDoc{Subject: subject, Lead: []string{lead}, Rows: rows}
		if v.Message != "" {
			doc.After = []string{mailText(v.Message)}
		}
	}
	doc.Rows = append(doc.Rows, [2]string{"Valid until", dayText(v.ExpiresOn)})
	doc.To = to
	if env.origin != "" && env.key != nil {
		view := env.origin + pathVoucher + "?" + url.Values{qToken: {signCode(env.key, kindVoucher, v.Secret)}}.Encode()
		doc.Links = [][2]string{{"Your voucher, to print", view}}
		if kind == mailVoucherGift {
			doc.Links = append(doc.Links, [2]string{"Book an appointment", env.origin + pathSlots})
		}
	}
	doc.Foot = salonFoot(env.set)
	return doc.out()
}
