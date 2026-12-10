-- +goose Up
CREATE TABLE lst_enquiries (
  id bigserial PRIMARY KEY,
  submission_id text NOT NULL UNIQUE,
  form_slug text NOT NULL,
  entity_id text,
  contact_id text,
  kind text NOT NULL DEFAULT '' CHECK (kind IN ('', 'viewing', 'info', 'offer')),
  status text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'contacted', 'booked', 'closed')),
  confirmed_at timestamptz,
  routed text NOT NULL DEFAULT '' CHECK (routed IN ('', 'contact', 'owner', 'none')),
  staff_mail text NOT NULL DEFAULT '' CHECK (staff_mail IN ('', 'sent', 'unavailable', 'rate_limited', 'failed', 'none')),
  reply_mail text NOT NULL DEFAULT '' CHECK (reply_mail IN ('', 'sent', 'unavailable', 'rate_limited', 'failed', 'none')),
  confirm_mail text NOT NULL DEFAULT '' CHECK (confirm_mail IN ('', 'sent', 'unavailable', 'rate_limited', 'failed', 'none')),
  sweep_pass bigint NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX lst_enquiries_entity_idx ON lst_enquiries (entity_id);
CREATE INDEX lst_enquiries_list_idx ON lst_enquiries (created_at DESC, id DESC);
CREATE INDEX lst_enquiries_status_idx ON lst_enquiries (status);
