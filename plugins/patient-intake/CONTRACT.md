# Patient-intake contract

Canonical names for patient-intake and the themes, site types and kits built on it. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `scaffold`, `fill`, `link`, `inbox` (this plugin, one part after another), clinic-ready (the service-booking additions), `theme`, `site-type`, `kit`. Sections 1 to 21 follow the order of the plugin's design items. A later part adds a numbered `<part> additions` section after section 21 and before the appendices; the Journeys table stays last. New columns, settings, routes, mail kinds and schema properties are added there, never by renaming a name below. Vertical words (the kind of business the first kit is for) appear in section 19 only; every other name is neutral.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `patient-intake` | scaffold | manifest `name`, folder, route prefix `/p/patient-intake/` |
| DB schema | `plugin_patient_intake` | scaffold | one schema per plugin |
| version | `0.1.0` | scaffold | the plugin's own semver |
| `sdk` | `^0.30` | scaffold | needs `data.seal` (SDK 0.30), `page_query` (SDK 0.27) and `page_paths` (SDK 0.24); `plugin.json` `sdk` matches the `hatamoto.dev/sdk` version in `go.mod` |
| description | "Pre-visit forms with consent and a typed signature: form builder, answers encrypted at rest, named readers, retention per form and a link in booking emails." | scaffold | 156 characters; registry rule 20 to 160, no URL; no `"`, backslash, pipe or `&` |

## 2. Prefix

`pti` is long enough to grep and apart from `sb` (stay-booking) and `sbk` (service-booking); `pi` is too short.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| tables | `pti_*` | scaffold | schema `plugin_patient_intake`, section 9 |
| CSS | `.pti`, `.pti-*` | theme | section 15 |
| flow section types | `pti_*` | fill | section 13; `intake_cta` keeps a plain name |

## 3. Permissions

All plain; nothing Handle-with-care. All declared by the scaffold so the install review does not change between 0.1.0 parts.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `db` | permission | scaffold | forms, people, sealed responses, section 9 |
| `settings` | permission | scaffold | owner settings, section 8 |
| `mail.send` | permission | scaffold | receipts, staff notices, sent form links, access requests; never answers (section 14) |
| `data.seal` | permission | scaffold | every answer step, the link key and the person key are sealed at rest (section 10) |
| `log` | permission | scaffold | errors without values |

Not requested: `entities.read` (no feature reads entries: the `intake_cta` section carries the form slug in its own content and the service-to-form mapping lives in service-booking), `http.fetch`, `site.scripts`, `forms.read`, `client.key`, `cookies` (the link carries the token), `entities.write.own` (so the manifest declares no `entity_schema`; see section 18). Adding a permission before the first release is free; after it the owner must approve (existing installs re-grant).

## 4. Page paths and kit pages

Both pages use kit schema `intake-page`, url_pattern `/{path}`. Manifest `page_paths` are these two paths, exact (2 of 16): a locale-prefixed copy is not covered. The placeholder block works as in service-booking section 4.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `/intake` | kit slug `intake` (root) | fill | the form flow (`pti_step`, `pti_unchanged`, `pti_notice`) |
| `/intake/done` | kit slug `done`, parent `intake` | fill | `pti_done` |
| placeholder block | content block with `props.anchor` `patient-intake` | fill | the page hook replaces it; without one it appends |

## 5. `page_query` (3 keys)

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `t` | /intake, /intake/done | fill | response token (section 10) |
| `step` | /intake | fill | 1-based step number |
| `f` | /intake | fill | form slug; website starts only |

3 of 16 (`MaxPageQueryKeys`); first value only; values over 256 bytes dropped.

## 6. Public routes

Manifest path; served at `/p/patient-intake<path>`; `public: true`, no roles. A failed or refused request shows one friendly page and gives no reason.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET /start` | public | link, fill | opens a booking link (`?v=1&d=...`, section 17) or a site start (`?f=<slug>`); creates or resumes the response; 303 to `/intake?t=<token>&step=N` |
| `POST /step` | public | fill | saves one step: `t`, `step`, `go` = `next`, `back` or `save`; 303 to `/intake?t=&step=N` |
| `POST /unchanged` | public | fill | "No changes" on the short form; 303 to `/intake/done?t=` |
| `POST /sign` | public | fill | consents and typed signature, final submit; 303 to `/intake/done?t=` |

## 7. Admin `ui` and admin routes

Title "Forms", roles `["owner","editor"]`. Tabs: Inbox, Forms, Send a form, Readers, Settings. Routes are served at `/api/v1/p/patient-intake/admin/<path>`; the user id and role come from the host (`user.id`, `user.role`).

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| Reader | role `owner`, or a `pti_readers` row for `user.id` | inbox | only a reader opens answers |
| `GET status` | owner, editor | scaffold | |
| `GET inbox?day=YYYY-MM-DD` | owner, editor | inbox | names, form, status; the flag count only for readers |
| `GET responses/{id}` | reader | inbox | writes `pti_access_log` `open` |
| `POST responses/{id}/reviewed` | reader | inbox | writes `review` |
| `GET responses/{id}/print` | reader | inbox | standalone print page (`?format=print` style, as stay-booking check-in); writes `print` |
| `GET people/{id}/export` | owner | inbox | writes `export` |
| `POST people/{id}/erase` | owner | inbox | writes `erase` |
| `GET forms` | owner, editor | fill | |
| `GET forms/{id}` | owner, editor | fill | |
| `POST forms` | owner | fill | editors read forms, never edit them |
| `PUT forms/{id}` | owner | fill | |
| `POST forms/{id}/clone` | owner | fill | |
| `POST forms/{id}/publish` | owner | fill | refused without `retention_months` |
| `POST forms/{id}/archive` | owner | fill | |
| `GET consent-texts` | owner | fill | |
| `POST consent-texts` | owner | fill | a new version row; old versions stay |
| `GET readers` | owner | inbox | |
| `POST readers` | owner | inbox | |
| `DELETE readers/{user}` | owner | inbox | |
| `POST access-request` | editor | inbox | queues mail kind `access_request` to the owner |
| `POST send` | owner, editor | link | sends a form link by mail (`form_link`) |
| `GET key` | owner | link | shows the link key once after a rotate |
| `POST key/rotate` | owner | link | 24 h overlap with the previous key |
| `POST key/test` | owner | link | checks that a link built with the current key opens |

## 8. Settings keys

`settings_schema` keys. The link key is not a setting.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `notify_email` | string, empty = site admin email | scaffold | address for the staff notice |
| `guardian_age` | integer 12 to 21, default 16 | scaffold | under this age a guardian signs |
| `contact_phone` | string | scaffold | done page: "Something to add? Call ..." and the failed-link page |
| `demo_banner` | boolean, default false | scaffold | every form page shows the banner text of section 19 |
| link key | not a setting | link | generated by the plugin, sealed in `pti_meta`, shown once in Settings, rotated with a 24 h overlap |

## 9. Migrations and tables

The scaffold ships `001_scaffold.sql` with every table. `002_fill.sql`, `003_link.sql` and `004_inbox.sql` are reserved for columns a phase needs; a file may be absent and its number stays unused. Plugin role, no functions or triggers.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `pti_meta` | key, value (sealed), `rotated_at` | scaffold | current link key, previous link key, person key |
| `pti_forms` | id, `slug`, `title`, `status` (`draft`, `live`, `archived`), `starter` bool, `retention_months` (null until set), `valid_months`, `short_form` bool, `site_start` bool, `current_version` | scaffold | |
| `pti_form_versions` | `form`, `version`, `definition` jsonb, `published_at`, `by` | scaffold | one row per publish |
| `pti_consent_texts` | `key`, `version`, `title`, `body`, `created_at`, `by` | scaffold | |
| `pti_people` | id, `name`, `email`, `email_key`, `birth_key`, `created_at`, `last_seen_at` | scaffold | keys are HMAC-SHA256 under the person key (section 10) |
| `pti_responses` | id, `person`, `form`, `form_version`, `kind` (`full`, `unchanged`), `status` (`started`, `done`, `reviewed`), `booking_ref`, `appointment_at`, `staff_name`, `flags` int, `source` (`booking`, `sent`, `site`), `created_at`, `submitted_at`, `reviewed_by`, `reviewed_at`, `draft_until`, `keep_until` | scaffold | one per booking ref and form |
| `pti_response_steps` | `response`, `step`, sealed text, `saved_at` | scaffold | |
| `pti_consents` | `response`, `person`, `text_key`, `version`, `typed_name`, `signer` (`self`, `guardian`), `guardian_name`, `signed_at`, `marketing` bool | scaffold | |
| `pti_links` | id, `token_hash` (sha256), `response`, `kind` (`booking`, `sent`, `site`), `expires_at`, `created_at` | scaffold | |
| `pti_readers` | `user_id`, `added_by`, `added_at` | scaffold | |
| `pti_access_requests` | `user_id`, `requested_at` | scaffold | |
| `pti_access_log` | id, `user_id`, `response_id`, `action` (`open`, `print`, `review`, `export`, `erase`), `at` | scaffold | |
| `pti_mail_queue` | `kind`, `to`, `subject`, `body` (no answers), `attempts`, `next_at` | scaffold | |
