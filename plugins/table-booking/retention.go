package main

// dietRetentionSQL ($1 days, $2 batch) deletes the dietary and the staff note
// of bookings whose visit ended more than $1 days ago.
const dietRetentionSQL = `WITH u AS (UPDATE tb_bookings SET diet_sealed = NULL, staff_note = NULL
  WHERE id IN (SELECT id FROM tb_bookings WHERE (diet_sealed IS NOT NULL OR staff_note IS NOT NULL)
    AND ends_at < now() - make_interval(days => $1::int) LIMIT $2::int)
  RETURNING 1) SELECT jsonb_build_object('n', (SELECT count(*) FROM u))`

// guestNoteRetentionSQL ($1 days, $2 batch) deletes the sealed note of guests
// whose note was last written more than $1 days ago and who have no visit that
// ended within, or is still ahead of, the last $1 days.
const guestNoteRetentionSQL = `WITH u AS (UPDATE tb_guests SET note_sealed = NULL
  WHERE id IN (SELECT g.id FROM tb_guests g WHERE g.note_sealed IS NOT NULL
    AND g.updated_at < now() - make_interval(days => $1::int)
    AND NOT EXISTS (SELECT 1 FROM tb_bookings b WHERE b.guest_id = g.id
      AND b.ends_at >= now() - make_interval(days => $1::int)) ORDER BY g.id LIMIT $2::int)
  RETURNING 1) SELECT jsonb_build_object('n', (SELECT count(*) FROM u))`

// anonymiseBookingsSQL ($1 months, $2 batch) blanks the personal data of
// bookings whose visit ended more than $1 months ago and drops their queued
// mail. The row stays, with its party, times, status, tables and money links
// (payment rows, gift card and amount), because payments refer to it. Held
// bookings are left to the expiry.
const anonymiseBookingsSQL = `WITH u AS (UPDATE tb_bookings SET name = NULL, email = NULL, phone = NULL, occasion = '',
    diet_sealed = NULL, staff_note = NULL, token_sealed = NULL, guest_id = NULL,
    stripe_customer_id = NULL, stripe_payment_method_id = NULL, anonymised_at = now(), updated_at = now()
  WHERE id IN (SELECT id FROM tb_bookings WHERE anonymised_at IS NULL AND status <> 'held'
    AND ends_at < now() - make_interval(months => $1::int) ORDER BY id LIMIT $2::int)
  RETURNING id),
m AS (DELETE FROM tb_mail_queue WHERE booking_id IN (SELECT id FROM u) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM u))`

// purgeGuestsSQL ($1 months, $2 batch) deletes guest records untouched for $1
// months that no booking refers to any more.
const purgeGuestsSQL = `WITH d AS (DELETE FROM tb_guests WHERE id IN (SELECT g.id FROM tb_guests g
  WHERE g.updated_at < now() - make_interval(months => $1::int)
    AND NOT EXISTS (SELECT 1 FROM tb_bookings b WHERE b.guest_id = g.id) ORDER BY g.id LIMIT $2::int) RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// retention clears what is past its keeping time: notes by the end of the
// visit, then the personal data of old bookings, then guests nothing refers to.
func retention(s engineSettings) {
	batches("diet", dietRetentionSQL, s.DietDays, batchSize)
	batches("guest notes", guestNoteRetentionSQL, s.DietDays, batchSize)
	batches("anonymise", anonymiseBookingsSQL, s.BookingMonths, batchSize)
	batches("guests", purgeGuestsSQL, s.BookingMonths, batchSize)
}
