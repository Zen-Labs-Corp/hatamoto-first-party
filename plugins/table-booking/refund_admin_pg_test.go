package main

import (
	"fmt"
	"net/http"
	"strconv"
	"testing"
)

func refundAs(t *testing.T, id int64, status string) {
	t.Helper()
	code, body := adminPost(t, refundPattern, map[string]string{"id": strconv.FormatInt(id, 10)}, asOwner, `{}`)
	if code != http.StatusOK || body["status"] != status {
		t.Fatalf("refund = %d %v, want %s", code, body, status)
	}
}

func TestOwnerRefundDepositPG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	id := map[string]string{"id": strconv.FormatInt(b.ID, 10)}
	if code, _ := adminPost(t, refundPattern, id, asEditor, `{}`); code != http.StatusForbidden {
		t.Fatalf("editor got %d", code)
	}
	if len(f.calls("POST /v1/refunds")) != 0 {
		t.Fatal("an editor refund reached Stripe")
	}
	refundAs(t, b.ID, "refunded")
	row := count(t, e, `SELECT id FROM tb_payments WHERE booking_id = $1`, b.ID)
	reqs := f.calls("POST /v1/refunds")
	if len(reqs) != 1 || reqs[0].Idem != fmt.Sprintf("tb-%s-refund-%d-0", mustSite(t), row) || reqs[0].Form.Get("amount") != "3000" {
		t.Fatalf("refund requests = %+v", reqs)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status = 'refunded' AND refunded_cents = 3000`, row); n != 1 {
		t.Error("the row is not refunded")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'refund' AND booking_id = $1`, b.ID); n != 1 {
		t.Errorf("%d refund mails", n)
	}
}

func TestOwnerRefundTwiceOncePG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	refundAs(t, b.ID, "refunded")
	refundAs(t, b.ID, "nothing")
	if n := len(f.calls("POST /v1/refunds")); n != 1 {
		t.Errorf("%d refund calls", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'refund' AND booking_id = $1`, b.ID); n != 1 {
		t.Errorf("%d refund mails", n)
	}
}

// A refund Stripe does not answer stays queued as refund_due for the cron.
func TestOwnerRefundQueuedWhenStripeDownPG(t *testing.T) {
	e := openPG(t)
	b, f := paidDeposit(t, e)
	f.failPath("POST /v1/refunds", 503, `{}`)
	refundAs(t, b.ID, "queued")
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE booking_id = $1 AND status = 'refund_due'`, b.ID); n != 1 {
		t.Error("the row is not waiting")
	}
}
