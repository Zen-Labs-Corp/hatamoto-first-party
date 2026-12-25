-- +goose Up
-- Whole homes, balance payments and house guide. Defaults keep every hotel row as it was.
ALTER TABLE stay_room_types ADD COLUMN stay_kind text NOT NULL DEFAULT 'room' CHECK (stay_kind IN ('room', 'entire_place'));
ALTER TABLE stay_room_types ADD COLUMN turnover_nights int NOT NULL DEFAULT 0 CHECK (turnover_nights BETWEEN 0 AND 3);
ALTER TABLE stay_rate_plans ADD COLUMN weekly_discount_percent int NOT NULL DEFAULT 0 CHECK (weekly_discount_percent BETWEEN 0 AND 90);
ALTER TABLE stay_rate_plans ADD COLUMN monthly_discount_percent int NOT NULL DEFAULT 0 CHECK (monthly_discount_percent BETWEEN 0 AND 90);
ALTER TABLE stay_rate_plans ADD COLUMN balance_days_before int NOT NULL DEFAULT 30 CHECK (balance_days_before BETWEEN 0 AND 365);

-- Weekday masks: Monday = 1 up to Sunday = 64, NULL = every day, 0 = no day.
ALTER TABLE stay_restrictions ADD COLUMN arrival_days smallint CHECK (arrival_days IS NULL OR arrival_days BETWEEN 0 AND 127);
ALTER TABLE stay_restrictions ADD COLUMN departure_days smallint CHECK (departure_days IS NULL OR departure_days BETWEEN 0 AND 127);
ALTER TABLE stay_restrictions DROP CONSTRAINT stay_restrictions_min_stay_check;
ALTER TABLE stay_restrictions ADD CONSTRAINT stay_restrictions_min_stay CHECK (min_stay IS NULL OR min_stay BETWEEN 1 AND 90);

-- Stays of up to 90 nights. The per-kind limit is enforced by the plugin.
ALTER TABLE stay_holds DROP CONSTRAINT stay_holds_check;
ALTER TABLE stay_holds ADD CONSTRAINT stay_holds_nights CHECK (check_out > check_in AND check_out - check_in <= 90);

-- Bumped by every hold of the unit: a concurrent hold that read the old value writes nothing and retries.
ALTER TABLE stay_units ADD COLUMN hold_seq bigint NOT NULL DEFAULT 0;

-- Balance payment of a stay.
ALTER TABLE stay_bookings ADD COLUMN balance_due date;
ALTER TABLE stay_bookings ADD COLUMN balance_paid_at timestamptz;
ALTER TABLE stay_bookings ADD COLUMN balance_reminded smallint NOT NULL DEFAULT 0 CHECK (balance_reminded BETWEEN 0 AND 2);
ALTER TABLE stay_payments ADD COLUMN kind text NOT NULL DEFAULT 'deposit' CHECK (kind IN ('deposit', 'balance'));

-- Calendar feeds: failure count, alert time and two more channels.
ALTER TABLE stay_ical_feeds ADD COLUMN fail_count int NOT NULL DEFAULT 0;
ALTER TABLE stay_ical_feeds ADD COLUMN alerted_at timestamptz;
ALTER TABLE stay_ical_feeds DROP CONSTRAINT stay_ical_feeds_channel_check;
ALTER TABLE stay_ical_feeds ADD CONSTRAINT stay_ical_feeds_channel CHECK (channel IN ('booking', 'airbnb', 'expedia', 'vrbo', 'google', 'outlook', 'icloud', 'other'));

-- Owner texts for the new mails.
ALTER TABLE stay_email_templates DROP CONSTRAINT stay_email_templates_kind_check;
ALTER TABLE stay_email_templates ADD CONSTRAINT stay_email_templates_kind CHECK (kind IN ('confirmation', 'cancellation', 'pre_arrival',
  'balance_due', 'balance_reminder', 'balance_paid', 'guide_ready', 'owner_feed_broken', 'owner_feed_recovered', 'owner_balance_unpaid'));
