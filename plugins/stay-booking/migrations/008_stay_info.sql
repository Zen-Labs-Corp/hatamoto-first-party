-- +goose Up
-- Private arrival details of a whole home, shown on the guest's stay page inside the guide window. The door code and the wifi password are sealed by the host: no route returns them to the admin.
CREATE TABLE stay_info (
  room_type_id text PRIMARY KEY REFERENCES stay_room_types (id),
  address text NOT NULL DEFAULT '' CHECK (length(address) <= 300),
  arrival_window text NOT NULL DEFAULT '' CHECK (length(arrival_window) <= 60),
  directions text NOT NULL DEFAULT '' CHECK (length(directions) <= 2000),
  access_code_sealed text CHECK (access_code_sealed IS NULL OR length(access_code_sealed) <= 4096),
  wifi_name text NOT NULL DEFAULT '' CHECK (length(wifi_name) <= 64),
  wifi_password_sealed text CHECK (wifi_password_sealed IS NULL OR length(wifi_password_sealed) <= 4096),
  updated_at timestamptz NOT NULL DEFAULT now()
);

