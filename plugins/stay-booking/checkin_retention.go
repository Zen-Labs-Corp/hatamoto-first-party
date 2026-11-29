package main

import "time"

const (
	retainBatch   = 200
	retainBatches = 5
)

// pastRetention is the date rule shared by the retention statements: the
// booking's check-out (a cancelled booking: the earlier of check-out and the
// cancellation day) is before the cut-off date $1.
const pastRetention = `CASE WHEN b.status = 'cancelled'
  THEN least(b.check_out, COALESCE(b.cancelled_at::date, b.check_out)) ELSE b.check_out END < $1::date`

// checkinRetention deletes the registration data of stays that ended more than
// retention_id_days ago: the guests' names, nationality, birth date and sealed
// fields, and the typed signature with its time. The status stays "done", so
// the booking still shows it was checked in. The cut-off date is computed here
// from the plugin clock, not by the database, so a test can set it. It works
// in bounded batches while over() is false, goes on where it stopped next run,
// and a second run finds nothing to change. Rows whose booking is gone are
// deleted.
func checkinRetention(over func() bool) error {
	s, _ := loadCheckinSettings()
	at := now().UTC()
	cut := at.AddDate(0, 0, -s.RetentionDays).Format(dateLayout)
	stamp := at.Format(time.RFC3339)
	steps := []struct {
		sql  string
		args []any
	}{
		{`UPDATE stay_checkin_guests SET fields_sealed = '', fields_masked = '{}'::jsonb, first_name = '', surname = '',
  nationality = '', birth_date = NULL, complete = false, deleted_at = $2::timestamptz, updated_at = $2::timestamptz
WHERE id IN (SELECT g.id FROM stay_checkin_guests g JOIN stay_bookings b ON b.id = g.booking_id
  WHERE g.deleted_at IS NULL AND ` + pastRetention + ` ORDER BY g.id LIMIT $3::int)`, []any{cut, stamp, retainBatch}},
		{`UPDATE stay_checkin SET signed_name = '', signed_at = NULL, id_deleted_at = $2::timestamptz, updated_at = $2::timestamptz
WHERE booking_id IN (SELECT c.booking_id FROM stay_checkin c JOIN stay_bookings b ON b.id = c.booking_id
  WHERE c.id_deleted_at IS NULL AND ` + pastRetention + ` ORDER BY c.booking_id LIMIT $3::int)`, []any{cut, stamp, retainBatch}},
		{`DELETE FROM stay_checkin_guests WHERE id IN (SELECT g.id FROM stay_checkin_guests g
  WHERE NOT EXISTS (SELECT 1 FROM stay_bookings b WHERE b.id = g.booking_id) ORDER BY g.id LIMIT $1::int)`, []any{retainBatch}},
		{`DELETE FROM stay_checkin WHERE booking_id IN (SELECT c.booking_id FROM stay_checkin c
  WHERE NOT EXISTS (SELECT 1 FROM stay_bookings b WHERE b.id = c.booking_id) ORDER BY c.booking_id LIMIT $1::int)`, []any{retainBatch}},
	}
	for _, st := range steps {
		for range retainBatches {
			if over() {
				return nil
			}
			n, err := dbExecN(st.sql, st.args...)
			if err != nil {
				return err
			}
			if n < retainBatch {
				break
			}
		}
	}
	return nil
}

// idDeletesOn is the day the registration data of a stay is deleted: the
// first day after check-out plus the retention days. It is computed, not
// stored, so a changed setting applies at once.
func idDeletesOn(checkOut string, days int) string {
	d, err := time.Parse(dateLayout, checkOut)
	if err != nil {
		return ""
	}
	return d.AddDate(0, 0, days+1).Format(dateLayout)
}

// retentionDay is the day retention counts from: the check-out, or for a
// cancelled booking the earlier of check-out and the cancellation day, as in
// pastRetention.
func retentionDay(status, checkOut, cancelledOn string) string {
	if status == "cancelled" && len(cancelledOn) >= len(dateLayout) && cancelledOn[:len(dateLayout)] < checkOut {
		return cancelledOn[:len(dateLayout)]
	}
	return checkOut
}
