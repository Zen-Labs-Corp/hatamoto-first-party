-- +goose Up
-- Owner screens: per-variant untracked stock, restock bookkeeping, daily job runs.

-- false = the variant sells without limit and never reserves.
ALTER TABLE stock ADD COLUMN tracked boolean NOT NULL DEFAULT true;

-- How many units of a line went back to stock through refunds.
ALTER TABLE order_lines ADD COLUMN restocked integer NOT NULL DEFAULT 0 CHECK (restocked >= 0 AND restocked <= qty);

-- One row per job and UTC day, so a daily job runs once.
CREATE TABLE daily_runs (
  job text NOT NULL CHECK (job ~ '^[a-z_]{1,40}$'),
  day date NOT NULL,
  digest text NOT NULL DEFAULT '',
  ran_at timestamptz NOT NULL,
  PRIMARY KEY (job, day)
);

CREATE INDEX withdrawals_order ON withdrawals (order_id);
