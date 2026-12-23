package main

import "time"

const (
	deskRetainBatch   = 200
	deskRetainBatches = 5
)

// retainClientsSQL deletes a batch of clients nobody has seen since the cut
// ($1) and anonymises their bookings in the same statement: no client, no name,
// no manage link, no Stripe customer or card and no visit address, postcode or
// access notes, while the times, the status, the arrival window and the money
// stay for the accounts. Their notes go by ON DELETE CASCADE and
// their test records with them. A client with a booking starting on or after
// the cut is kept, whatever its status; one whose bookings all started before
// it is not, even when a past visit was never marked done. $2 the batch size. Rows
// another run has locked are skipped.
const retainClientsSQL = `WITH c AS (SELECT cl.id FROM sbk_clients cl
   WHERE COALESCE(cl.last_visit_at, cl.created_at) < $1::timestamptz
     AND NOT EXISTS (SELECT 1 FROM sbk_bookings b WHERE b.client_id = cl.id
       AND b.starts_at >= $1::timestamptz)
   ORDER BY cl.id LIMIT $2::int FOR UPDATE SKIP LOCKED),
 b AS (UPDATE sbk_bookings SET client_id = NULL, guest_name = '', secret = NULL,
     stripe_customer_id = NULL, stripe_payment_method_id = NULL,
     address = '', postcode = '', access_notes = '', updated_at = now()
   WHERE client_id IN (SELECT id FROM c) RETURNING 1),
 t AS (DELETE FROM sbk_test_records WHERE client_id IN (SELECT id FROM c) RETURNING 1),
 d AS (DELETE FROM sbk_clients WHERE id IN (SELECT id FROM c) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// retainTestsSQL deletes a batch of test records recorded before the cut ($1).
const retainTestsSQL = `WITH d AS (DELETE FROM sbk_test_records WHERE id IN (
   SELECT id FROM sbk_test_records WHERE created_at < $1::timestamptz ORDER BY id LIMIT $2::int) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// retainAuditSQL deletes a batch of audit rows written before the cut ($1).
const retainAuditSQL = `WITH d AS (DELETE FROM sbk_audit WHERE id IN (
   SELECT id FROM sbk_audit WHERE created_at < $1::timestamptz ORDER BY id LIMIT $2::int) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// deskRetention removes what the settings say is too old: clients (with their
// notes and test records, their bookings kept anonymised), test records, and
// audit rows. The cut-offs come from the plugin clock, not the database, so a
// test can set them. It works in bounded batches while over() is false, goes
// on where it stopped next run, and a second run finds nothing to change. A
// settings read that fails skips the whole step: no retention runs on defaults
// it could not confirm.
func deskRetention(over func() bool) error {
	set, err := loadSettingsStrict()
	if err != nil {
		return err
	}
	at := now().UTC()
	clientCut := at.AddDate(0, -int(set.RetentionClientMonths), 0).Format(time.RFC3339)
	testCut := at.AddDate(0, -int(set.RetentionTestMonths), 0).Format(time.RFC3339)
	steps := []struct{ sql, cut string }{
		{retainClientsSQL, clientCut},
		{retainTestsSQL, testCut},
		{retainAuditSQL, clientCut},
	}
	for _, st := range steps {
		for range deskRetainBatches {
			if over() {
				return nil
			}
			var out struct {
				N int64 `json:"n"`
			}
			if err := dbJSON(st.sql, &out, st.cut, deskRetainBatch); err != nil {
				return err
			}
			if out.N < deskRetainBatch {
				break
			}
		}
	}
	return nil
}
