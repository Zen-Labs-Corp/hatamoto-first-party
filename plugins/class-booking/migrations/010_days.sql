-- +goose Up
-- Desk days: rule and session kind, rule title and cancel window, nullable class for day rows,
-- room arrival text, day-scoped products, per-booking card refund state, booking_failed_refunded mail.
ALTER TABLE cb_rules ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'class' CONSTRAINT cb_rules_kind_chk CHECK (kind IN ('class', 'day'));
ALTER TABLE cb_rules ADD COLUMN IF NOT EXISTS title text NOT NULL DEFAULT '' CONSTRAINT cb_rules_title_chk CHECK (length(title) <= 80);
ALTER TABLE cb_rules ADD COLUMN IF NOT EXISTS cancel_hours integer NOT NULL DEFAULT 14 CONSTRAINT cb_rules_cancel_hours_chk CHECK (cancel_hours BETWEEN 0 AND 168);
ALTER TABLE cb_rules ALTER COLUMN class_id DROP NOT NULL;
ALTER TABLE cb_rules DROP CONSTRAINT IF EXISTS cb_rules_class_kind_chk;
ALTER TABLE cb_rules ADD CONSTRAINT cb_rules_class_kind_chk CHECK (kind = 'day' OR class_id IS NOT NULL);
ALTER TABLE cb_rules DROP CONSTRAINT IF EXISTS cb_rules_duration_chk;
ALTER TABLE cb_rules ADD CONSTRAINT cb_rules_duration_chk CHECK (duration_minutes BETWEEN 5 AND 1440 AND (kind = 'day' OR duration_minutes <= 480));
ALTER TABLE cb_sessions ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'class' CONSTRAINT cb_sessions_kind_chk CHECK (kind IN ('class', 'day'));
ALTER TABLE cb_sessions ALTER COLUMN class_id DROP NOT NULL;
ALTER TABLE cb_sessions DROP CONSTRAINT IF EXISTS cb_sessions_class_kind_chk;
ALTER TABLE cb_sessions ADD CONSTRAINT cb_sessions_class_kind_chk CHECK (kind = 'day' OR class_id IS NOT NULL);
CREATE INDEX IF NOT EXISTS cb_sessions_kind_starts_idx ON cb_sessions (kind, starts_at);
ALTER TABLE cb_rooms ADD COLUMN IF NOT EXISTS arrival_text text NULL CONSTRAINT cb_rooms_arrival_chk CHECK (arrival_text IS NULL OR length(arrival_text) <= 1000);
ALTER TABLE cb_products DROP CONSTRAINT IF EXISTS cb_products_applies_to_chk;
ALTER TABLE cb_products ADD CONSTRAINT cb_products_applies_to_chk CHECK (applies_to = 'all' OR applies_to ~ '^category:.{1,80}$' OR applies_to ~ '^room:[0-9]{1,19}$' OR applies_to = 'kind:day');
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS refund_state text NULL CONSTRAINT cb_bookings_refund_state_chk CHECK (refund_state IS NULL OR refund_state IN ('due', 'done'));
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS refund_cents integer NULL CONSTRAINT cb_bookings_refund_cents_chk CHECK (refund_cents IS NULL OR refund_cents >= 0);
ALTER TABLE cb_bookings ADD COLUMN IF NOT EXISTS hold_id bigint NULL REFERENCES cb_purchases (id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS cb_bookings_hold_idx ON cb_bookings (hold_id) WHERE hold_id IS NOT NULL;
ALTER TABLE cb_mail_queue DROP CONSTRAINT IF EXISTS cb_mail_queue_kind_chk;
ALTER TABLE cb_mail_queue ADD CONSTRAINT cb_mail_queue_kind_chk CHECK (kind IN ('signin_link', 'booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder', 'session_cancelled', 'purchase_receipt', 'membership_failed', 'register_link', 'booking_failed_refunded'));
ALTER TABLE cb_mail_templates DROP CONSTRAINT IF EXISTS cb_mail_templates_kind_chk;
ALTER TABLE cb_mail_templates ADD CONSTRAINT cb_mail_templates_kind_chk CHECK (kind IN ('signin_link', 'booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder', 'session_cancelled', 'purchase_receipt', 'membership_failed', 'register_link', 'booking_failed_refunded'));
