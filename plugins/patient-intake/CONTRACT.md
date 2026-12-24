# Patient-intake contract

Canonical names for patient-intake and the themes, site types and kits built on it. Later releases may append; never rename or renumber.

The Phase/owner column names the part that ships each item: `scaffold`, `fill`, `link`, `inbox` (this plugin, one part after another), clinic-ready (the service-booking additions), `theme`, `site-type`, `kit`. Sections 1 to 21 follow the order of the plugin's design items. A later part adds a numbered `<part> additions` section after section 21 and before the appendices; the Journeys table stays last. New columns, settings, routes, mail kinds and schema properties are added there, never by renaming a name below. Vertical words (the kind of business the first kit is for) appear in section 19 only; every other name is neutral.

## 1. Plugin

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `name` | `patient-intake` | scaffold | manifest `name`, folder, route prefix `/p/patient-intake/` |
| DB schema | `plugin_patient_intake` | scaffold | one schema per plugin |
| version | `0.1.0` | scaffold | the plugin's own semver |
| `sdk` | `^0.36` | scaffold | needs `mail.send` `private` (SDK 0.36, core `docs/PLUGIN_API.md`; served by the first core release that reports SDK 0.36.0, the one after v1.5.10), `data.seal` (SDK 0.30), `page_query` (SDK 0.27) and `page_paths` (SDK 0.24); an older host refuses the plugin visibly; `plugin.json` `sdk` matches the `hatamoto.dev/sdk` version in `go.mod` |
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
| `mail.send` | permission | scaffold | receipts, staff notices, sent form links, access requests; never answers; every mail is sent with `private: true` (section 14) |
| `data.seal` | permission | scaffold | every answer step, the link key and the person key are sealed at rest (section 10) |
| `log` | permission | scaffold | errors without values |
| `entities.read` | permission | link | `entities.get {path: "/intake"}` for the site origin of a sent form link (D4); nothing else is read |

Not requested: `http.fetch`, `site.scripts`, `forms.read`, `client.key`, `cookies` (the link carries the token), `entities.write.own` (so the manifest declares no `entity_schema`; see section 18). Adding a permission before the first release is free; after it the owner must approve (existing installs re-grant).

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
| `POST /unchanged` | public | link | short form: `go` = `same` (No changes, 303 `/intake/done?t=`) or `changed` (old answers copied, 303 `/intake?t=&step=1`) |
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
| `POST forms/{id}/publish` | owner | fill | refused without `retention_months`, and while a pinned consent text still has a [ blank (409, names the texts) |
| `POST forms/{id}/archive` | owner | fill | |
| `GET consent-texts` | owner | fill | |
| `POST consent-texts` | owner | fill | a new version row; old versions stay |
| `GET readers` | owner | inbox | |
| `POST readers` | owner | inbox | |
| `DELETE readers/{user}` | owner | inbox | |
| `POST access-request` | editor | inbox | queues mail kind `access_request` to the owner |
| `POST send` | owner, editor | link | sends a form link by mail (`form_link`) |
| `GET key` | owner | link | state and prefix only; never writes and never shows the key |
| `POST key/rotate` | owner | link | makes the first key or the next; the reply is the one place that shows the key; the previous key stays valid for 24 hours, section 17 |
| `POST key/test` | owner | link | checks that a link built with the current key opens |

## 8. Settings keys

`settings_schema` keys. The link key is not a setting.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `notify_email` | string, empty = site admin email | scaffold | address for the staff notice |
| `guardian_age` | integer 12 to 21, default 16 | scaffold | under this age a guardian signs |
| `contact_phone` | string | scaffold | done page: "Something to add? Call ..." and the failed-link page |
| `demo_banner` | boolean, default false | scaffold | every form page shows the banner text of section 19 |
| link key | not a setting | link | made by `POST key/rotate` (also the first key), sealed in `pti_meta`, shown once in that reply, rotated with the overlap of section 17 |

## 9. Migrations and tables

The scaffold ships `001_scaffold.sql` with every table. `002_fill.sql`, `003_link.sql` and `004_inbox.sql` are reserved for columns a phase needs; a file may be absent and its number stays unused. Plugin role, no functions or triggers.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `pti_meta` | key, value (sealed), `rotated_at` | scaffold | current link key, previous link key, person key; pairing mark `link-opened` (form slug, plain, `rotated_at` = when) |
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
| `pti_access_log` | id, `user_id`, `response_id` (nullable), `person_id` (nullable), `action` (`open`, `print`, `review`, `export`, `erase`), `at` | scaffold | no foreign key and no cascade: rows outlive the erase of a response or person and go only with the 2 year job; `export` and `erase` set `person_id`, the others `response_id` |
| `pti_mail_queue` | `kind`, `to`, `subject`, `body` (no answers), `attempts`, `next_at` | scaffold | |

## 10. Tokens and seal contexts

Never a value in a log line or mail.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| response token `t` | random, URL-safe; `pti_links.token_hash` holds its sha256 | fill | the only handle in the page URL; no cookie |
| `response:<response_id>:<step>` | seal context | fill | one per saved answer step |
| `meta:link-key` | seal context | link | the current link key |
| `meta:link-key-prev` | seal context | link | the previous link key, kept until the next rotate or 24 hours after this one, whichever comes first |
| `meta:person-key` | seal context | scaffold | the person key, generated on first use |
| `email_key`, `birth_key` | HMAC-SHA256 under the person key | fill | stored in `pti_people`; the plain email is stored, the birth date only as its key |
| person matching | a booking link matches an earlier person only by email key plus birth key, both known and equal; a name never matches (section 17) | fill, link | two family members sharing one email are never merged; a link without a matching birth date makes a new person |

## 11. Cron

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `upkeep` | every 1 h, `on_cron_upkeep` | inbox | seven jobs, batches of 500: send what is left in `pti_mail_queue` (a submit sends its receipt and staff notice itself); delete drafts past `draft_until` (last save + 7 days); delete responses past `keep_until`; delete links past `expires_at`; delete `pti_access_log` rows older than 2 years; delete people with nothing left; delete the previous link key 24 hours after its rotate |

## 12. Hooks

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `render.page` | on `/intake` and `/intake/done` | fill | replaces the placeholder block with the flow section |
| entity hooks | none | scaffold | |

A hook never fails a render because of its own settings or host errors: it leaves the page as core built it.

## 13. Sections

Themes reach plugin output through `section-dispatch` only. There is no partial: a theme that calls a plugin partial fails the page when the plugin is absent.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `intake_cta` | Content `form` (form slug), `label`, `note` | fill | the part that ships the plugin adds `patient-intake intake_cta` to `scripts/kit-free-sections.txt` (owned by the kit lane), else `check-kit.sh` step 6 fails the kit page; `pti_*` sections rely on `page_paths`; a link button to `/p/patient-intake/start?f=<slug>`, only for a live form with `site_start` on, else nothing |
| `pti_step` | flow | fill | one step of the form on `/intake` |
| `pti_unchanged` | flow | fill | the short form's "No changes" choice on `/intake` |
| `pti_done` | flow | fill | `/intake/done` |
| `pti_notice` | flow | fill | one friendly notice (expired link, closed form) on `/intake` |

## 14. Mail kinds

Answers are never in a mail. Every kind is sent with `mail.send` `private: true` (SDK 0.36), so the email log keeps no body and masks the recipients; the log still shows the subject, which therefore carries no name or form detail.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `receipt` | to the person: "Your form is with {site}" | inbox | no answers |
| `staff_notice` | to `notify_email`: "New form for Tue 14 Jan 10:00" and an admin link; the name is in the body only | inbox | no answers, no form name, no flags |
| `form_link` | to the person, from `POST send` | link | carries a `site` or `sent` link |
| `access_request` | to the owner, from `POST access-request` | inbox | names the editor, no answers |

## 15. CSS hooks

The theme styles only these. States use attributes (`aria-current`, `aria-invalid`, `disabled`), no extra classes.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `.pti` | root | fill | root of every plugin output |
| `.pti-steps` | block | fill | step list |
| `.pti-step` | element | fill | one step |
| `.pti-progress` | element | fill | progress line |
| `.pti-field` | element | fill | one field with label and help |
| `.pti-yesno` | element | fill | yes or no field |
| `.pti-more` | element | fill | the follow-up text of a yes or no field |
| `.pti-scale` | element | fill | labelled scale |
| `.pti-consent` | block | fill | one consent text and tick |
| `.pti-sign` | block | fill | typed signature |
| `.pti-saved` | element | fill | "Saved" line |
| `.pti-guardian` | block | fill | guardian name and signer choice |
| `.pti-done` | block | fill | done page |
| `.pti-notice` | block | fill | notices |
| `.pti-cta` | block | fill | `intake_cta` button |

## 16. Form definition

`pti_form_versions.definition` is JSON, `version` 1. The starter forms are listed in section 19.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| field types | `text`, `textarea`, `choice`, `multi`, `yesno`, `date`, `number`, `phone`, `email`, `address`, `scale`, `consent`, `signature` | fill | `yesno` has `more_on` (`yes`, `no`, `none`); `scale` has labelled buckets; `consent` names a text key; `signature` is a typed name |
| field props | `key`, `label`, `help`, `required`, `flag_if`, `options` | fill | `flag_if` is a value, or `yes` for a yes or no field; a match adds 1 to `pti_responses.flags` |
| step props | `title`, `fields`, `guardian_only` | fill | `guardian_only` steps show only when a guardian signs |
| live rule | a form cannot go `live` without `retention_months` | fill | `keep_until` = `submitted_at` + `retention_months` |
| starter forms | `starter` true, never `live`, clone to use | fill | slugs in section 19 |

## 17. Booking link

A link built by service-booking, opened at `GET /p/patient-intake/start`. Nothing readable is in the URL. The full format and a test vector are in the appendix "Link format"; `linkvector_test.go` decrypts the vector.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `v` | `1` | link | format version |
| `d` | base64url (no padding) of nonce (12 bytes) and AES-256-GCM ciphertext with tag | link | at most 2048 characters |
| key derivation | HKDF-SHA256 of the link key bytes, empty salt, info `intake-link v1`, 32 bytes | link | |
| plaintext keys | `f`, `b`, `at`, `n`, `e`, `p` (optional), `bd` (optional), `x` | link | compact JSON, appendix |
| expiry `x` | unix time, appointment start + 7 days | link | refused when now is past `x` |
| link key | `pik1_` + base64url of 32 random bytes | link | shared by copy with service-booking setting `intake_link_key` |
| rotation | the current key, and the previous one until the next rotate or 24 hours after this rotate, whichever comes first | link | links built with an older key stop opening; the reminder mail carries a link built with the key service-booking holds then |
| key hand-off | after a rotate the owner pastes the new key into service-booking `intake_link_key` within 24 hours | link | until then service-booking still builds links with the previous key, which still opens; after 24 hours those links fail |
| re-open after submit | a `done` or `reviewed` response: `/start` 303s to `/intake/done?t=` and the page shows only a neutral "Your form was already sent" text; no answer is ever rendered on a public page again | link, fill | a `started` response shows its own draft only |
| identity | holding a booking link does not prove who you are (the confirmed page shows it to whoever booked): the response is tied to an earlier person only when the email key and the birth key (`bd`) both match; a match on email and name alone is never made, the person is new and gets the full form, with no "Welcome back", no date of an earlier form and no earlier answer copied. A person made that way is never matched by Send a form: the send match (email key and name) only considers people who already have a sent response | link | the short form ("No changes") stays for sent links (staff chose the person) and for booking links whose birth date matched; "Something changed" on a booking link opens the full form empty |
| shared email | a second family member who uses the same booking email gets a separate response, keyed by booking ref plus form | link | never merged (section 10) |
| sealed value limits | an empty value is not sealed (nothing is stored for an empty step or birth date); a value over 65536 bytes (`data.seal` limit) is refused with a friendly error on that step, nothing is saved | fill | applies also to service-booking `video_link` and `birth_date` |
| resume rule | one response per booking ref and form; opening the link again resumes it | link | never a second response |
| failed open | one friendly page: "This link has expired or is not valid. Call {phone}." | link | no reason is given |

## 18. Entry schemas

The files `kit-schemas/<slug>.json` are bare schemas and `kit-schemas/<slug>.settings.json` the settings each kit entry must carry, as in service-booking section 18. They are not packed: a packed `schemas/` directory would make core install the type itself without its `url_pattern`. The manifest declares no `entity_schema`.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `intake-page` | `kit-schemas/intake-page.json` and `kit-schemas/intake-page.settings.json` (`url_pattern` `/{path}`) | scaffold | this plugin; appendix |
| `service`, `team-member`, `service-booking-page` | service-booking's `kit-schemas/` | clinic-ready | the team-member credential fields are named in service-booking section 28 |
| `condition` | kit-owned, reference copy in `kits/clinic/contract/condition.json` | kit | appendix; no plugin ships it |
| comments | off on every type | kit | |

## 19. Kit `clinic`

Vertical words are allowed here only. The kit is the first to use patient-intake with service-booking.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| starter form `health-history` | `starter` true, `valid_months` 12 | kit | general health history |
| starter form `dental-history` | `starter` true, `valid_months` 12 | kit | |
| starter form `muscles-and-joints` | `starter` true, `valid_months` 12 | kit | |
| starter form `talking-therapy` | `starter` true, `valid_months` 6 | kit | |
| starter form `child-and-guardian` | `starter` true, `valid_months` 12 | kit | a guardian signs |
| starter form `referral` | `starter` true, `valid_months` 12 | kit | |
| starter rule | status is never `live`; the owner clones one, sets `retention_months` and publishes | kit | |
| `demo_banner` copy | "Demo site: do not enter real health details" | kit | shown on every form page while `demo_banner` is on |
| `condition` | url `/conditions/{slug}` | kit | schema in the appendix |
| `service` | url `/treatments/{slug}`, archive `/treatments`, label Treatments | kit | |
| `team-member` | url `/practitioners/{slug}`, label Practitioners | kit | |
| `service-booking-page`, `intake-page` | url `/{path}` | kit | |
| kit form `contact` | fields `name` (required), `email` (required), `phone` (optional), `message` (required, help "Please do not send health details here."); retention 365 days, no IP, success message only | kit | `kit.forms` format of core |
| validity | a starter form's `valid_months` is how long a completed form counts for a returning person ("No changes") | kit | 12, and 6 for `talking-therapy` |

The directory `kits/clinic/` holds only `contract/condition.json` until the kit part adds `kits/clinic/kit.json`. It is not under `schemas/` because `kit pack` copies a top-level `schemas/` directory and core refuses a kit package that holds a directory; `contract/` is left out, as in `kits/tours`. `scripts/check-kit.sh` step 1 allows the file in the `clinic` kit only.

## 20. Renamed

Names that earlier programme text used and this contract replaced.

| Was | Now |
|---|---|
| partial `plugin/patient_intake/button` | section `intake_cta` (no partial, section 13) |
| link params `f b at n e x s` with an HMAC | params `v` and `d`, encrypted (section 17) |
| permission `entities.read` | requested by the link part for the site origin of a sent link (section 3) |
| `schemas/intake-page.json` | `kit-schemas/intake-page.json` and `kit-schemas/intake-page.settings.json` |
| `{"type":"object"}` | `{"type":"object","properties":{}}` |
| description of 173 characters | 156 characters (registry rule 20 to 160) |
| `sdk` `^0.30` | `^0.36`, for `mail.send` `private` (section 1) |
| link key overlap of 7 days | previous key kept until the next rotate or 24 hours (section 17) |

## 21. Schema notes

- `intake-page` carries `"properties": {}`: core refuses an object schema without `properties`.
- The `intake-page` files live in `kit-schemas/` with a settings file; `check-kit.sh` step 4 diffs the schemas a kit pastes for a plugin against that plugin's `kit-schemas/`.
- `condition` is kit-owned: no plugin has a `kit-schemas/condition.json`, so no parity step covers it until the kit part adds its own check.

## 22. Scaffold additions

The builder routes of section 7 (`GET forms` to `POST consent-texts`) ship with the scaffold, with the access section 7 gives them. What the scaffold adds to them:

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `DELETE forms/{id}` | owner | scaffold | only a form with no response; a starter is never deleted; else archive |
| draft version | `pti_form_versions` row with `published_at` null | scaffold | at most one per form; version = `current_version` + 1; publish stamps it |
| `buckets` | field prop of `scale` | scaffold | 2 to 11 labels |
| `text` | field prop of `consent` | scaffold | consent text key |
| `text_version` | field prop of `consent` | scaffold | set at publish to the latest version; a live form keeps it |
| consent text keys | `privacy`, `agreement`, `guardian`, `news` | scaffold | starter texts, version 1, blanks to fill |
| `more_on` values | `yes`, `no`, `none` | scaffold | as section 16 |
| cron `upkeep` | stub | scaffold | declared now; jobs per section 11 |

## 23. Fill additions

What the fill part settles on top of sections 6, 11, 13 and 17. `POST /unchanged` stays a section 6 name; the link part serves it (section 24).

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `POST /unchanged`, `pti_unchanged` | served by the link part (0.2.0); section 24 | link | the fill part did not declare the route |
| `GET /start` query | `?f=<slug>` in fill; `?v=&d=` for a link | fill | `?f=` is a site start, `?v=&d=` is a booking link (section 17) |
| `intake_cta` | the button renders for any `form` slug | fill | `/start` shows "This form is not open" for a form that is not live or has no `site_start` |
| `notify_email` empty | no staff notice | fill | the host gives no admin email to fall back on |
| staff notice body | text pointing to Forms in the site admin | fill | no URL, no answers |
| `step` query | `N`, `Ns`, `Ne`, `Nbig`, `Nbusy` | fill | step N; saved; errors shown; step too large; save busy |
| post names | `a.<key>`, `m.<key>`, `_name`, `_sign` | fill | answer, more-detail answer, the person name, the typed signature |
| site starts | at most 300 per hour | fill | over the limit shows the same friendly page |
| cron `upkeep` | 4 of the 6 jobs | fill | mail queue, drafts past `draft_until`, links past `expires_at`, people with nothing left |
| site start person | one person per start, not merged | fill | merging is the link part's returning-person match |
| guardian rule | reads the field `birth_date` | fill | a signer under `guardian_age` signs as guardian |

## 24. Link additions

What the link part (0.2.0) settles on top of sections 6, 8, 10 and 17.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET key` | owner only | link | never writes; answers state `none`, `ok` or `unreadable` and the prefix `pik1_` + 4 characters |
| `POST key/rotate` | owner only | link | makes the first key too; the only reply that carries the full key |
| `POST key/test` | owner only | link | builds a link with the current key and reads it back; "Working: a test link from Bookings opened {form title}." after a link opened with the current key, else "Not paired yet: no link from Bookings has opened a form." |
| `short_form` | opt-in per form | link | turns on "anything changed?" for returning people; starters have it on except `referral` |
| validity | `valid_months` counted from the last `full` response's `submitted_at` | link | the consents of that response must match the current pins |
| `go=changed` prefill | keys of fields of the same type in the same step | link | never consent or signature; resealed under `response:<new>:<n>`; only for a sent link, never for a booking link (section 17 "identity") |
| sent link | `source` `sent`, 14 days | link | a save never shortens it; mail `form_link` names neither the person nor the form |
| refusal status | 410 for an expired `x` or a form that is not live, 400 otherwise | link | the same body for all (section 17) |
| one token per open | a `pti_links` row per open of a booking link | link | only token hashes are stored; upkeep purges them with the other links |
| `003_link.sql` | not needed | link | the scaffold tables suffice; the number stays unused |

## 25. Inbox additions

What the inbox part (0.3.0) settles on top of sections 7, 8, 11 and 14.

| Name | Value | Phase/owner | Notes |
|---|---|---|---|
| `GET inbox?day=YYYY-MM-DD` | owner, editor | inbox | day in the site time zone, default today; rows keyed by `coalesce(appointment_at, submitted_at)`: a response without an appointment is listed under its submit day with `no_appointment`; a draft without an appointment is not listed; `flags` only for a reader; at most 500 rows |
| `GET responses/{id}` | owner, editor | inbox | reader only; a non-reader gets 403 `{"ok":false,"error":"You are not on the readers list for forms.","ask":true}`; `done` or `reviewed` only; the `open` row is written in the same statement before any answer is opened |
| `POST responses/{id}/reviewed` | owner, editor | inbox | reader only; writes `review`; the first reviewer is kept |
| `GET responses/{id}/print` | owner, editor | inbox | reader only; `text/html` page with a `<main>` and no admin markup; the admin page shows it as a print view (its frame cannot open a window); writes `print` |
| `POST access-request` | owner, editor | inbox | for an editor who is not a reader; an owner or reader gets `reader: true` and nothing is stored; one pending request per user |
| `GET news-optins` | owner | inbox | name and email of people whose latest `news` consent has `marketing`; no answers; not logged (the `action` set is closed) |
| dismiss | `DELETE readers/{user}` | inbox | also deletes a pending request; the Readers tab's Dismiss |
| reader identity | `user.id` | inbox | the host gives no user name or owner email: readers, requests, `reviewed_by` and the log hold ids; the page says "you" for the signed-in user |
| `access_request` recipient | `notify_email` | inbox | none when empty; the Readers tab lists the request either way (section 14 "to the owner") |
| export reply | `export` JSON and `text` | inbox | owner; every kept field: the person (name, email, dates; no keys), every response with its opened answers, consents, links (kind and expiry; no token hash), queued mail (kind, subject, date; no body) to the email unless another person shares it, access log rows about the person; each form definition is read once |
| erase body | `{"duty_checked": true}` | inbox | owner; 400 without; one statement deletes consents, responses (steps and links cascade), queued `receipt` and `form_link` mail to the email (not when another person shares the email: the queue has no person column) and the person; `pti_access_log` rows stay |
| cron `upkeep` | all seven jobs of section 11 | inbox | adds responses past `keep_until` and `pti_access_log` rows older than 2 years |
| `receipt`, `staff_notice` | shipped by the fill part | inbox | section 14 names phase inbox; nothing changes |
| `004_inbox.sql` | not needed | inbox | the scaffold tables suffice; the number stays unused |

## Appendix: intake-page schema

```json
{
  "type": "object",
  "properties": {}
}
```

## Appendix: condition schema

Reference copy; the kit owns the type.

```json
{
  "type": "object",
  "title": "Condition",
  "description": "A problem people come with: what it feels like, how you help and who to see.",
  "properties": {
    "summary": {
      "type": "string",
      "title": "Summary",
      "x-hm-field": "plaintext"
    },
    "image": {
      "type": "string",
      "title": "Image",
      "x-hm-field": "image"
    },
    "symptoms": {
      "type": "array",
      "title": "Symptoms",
      "items": {
        "type": "string"
      },
      "x-hm-field": "lines"
    },
    "how_we_help": {
      "type": "string",
      "title": "How we help",
      "x-hm-field": "richtext"
    },
    "treatments": {
      "type": "array",
      "title": "Treatments",
      "items": {
        "type": "string"
      },
      "x-entity-schema": "service",
      "maxItems": 12
    },
    "practitioners": {
      "type": "array",
      "title": "Practitioners",
      "items": {
        "type": "string"
      },
      "x-entity-schema": "team-member",
      "maxItems": 12
    },
    "urgent_care": {
      "type": "string",
      "title": "When to get urgent care",
      "description": "When to see a GP or get emergency care.",
      "x-hm-field": "richtext"
    },
    "order": {
      "type": "integer",
      "title": "Order",
      "minimum": 0
    }
  },
  "x-hm-order": [
    "summary",
    "image",
    "symptoms",
    "how_we_help",
    "treatments",
    "practitioners",
    "urgent_care",
    "order"
  ]
}
```

## Appendix: link format

Wire format: `GET /p/patient-intake/start?v=1&d=<d>`. service-booking builds `d` with a copy of this code (no import between plugins); patient-intake reads it.

Building `d`:

1. Decode the link key: drop the `pik1_` prefix and decode the rest as base64url without padding. The result is 32 bytes.
2. Derive the AES key: HKDF-SHA256 over those 32 bytes, empty salt, info `intake-link v1`, 32 bytes out.
3. Encode the plaintext as compact JSON, keys in the order below.
4. Seal with AES-256-GCM, a fresh random 12-byte nonce per link and empty additional data (the version is bound by the HKDF info).
5. `d` = base64url without padding (Go `base64.RawURLEncoding`) of nonce followed by ciphertext and tag. At most 2048 characters.

| Key | Value | Notes |
|---|---|---|
| `f` | form slug | required |
| `b` | booking ref | required; service-booking's ref alphabet |
| `at` | appointment start, RFC 3339 | required |
| `n` | name | required |
| `e` | email | required |
| `p` | staff display name | optional, omitted when empty |
| `bd` | birth date `YYYY-MM-DD` | optional, omitted when empty |
| `x` | unix expiry | required; `at` + 7 days |

Reader rules: `v` must be `1`. Parse the JSON (key order does not matter); refuse a payload missing `f`, `b`, `at`, `n`, `e` or `x`; ignore unknown keys, so a later part can add keys. Refuse when now is past `x`. Try the current key, then the previous one while it is kept (24 hours, rule `rotation` above). Any failure shows the one friendly page of section 17.

Test vector, from a generator that follows the steps above:

| Field | Value |
|---|---|
| link key | `pik1_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8` (bytes 0x00 to 0x1f) |
| derived AES key (hex) | `c1610a58fb915722d9ad8b331e991a3dd325e28e74dea79b50670db6c1cd7dbe` |
| nonce (hex) | `a0a1a2a3a4a5a6a7a8a9aaab` |
| plaintext | `{"f":"first-visit","b":"K7M2QX","at":"2027-01-12T10:00:00Z","n":"Alex Example","e":"alex@example.com","p":"Sam","bd":"1990-05-17","x":1800352800}` |
| `x` | `1800352800` (2027-01-19T10:00:00Z, `at` + 7 days) |
| `d` (231 characters) | `oKGio6SlpqeoqaqrSOpegCnirXob1EngzCk8xCpc8Vyk3Fyryn1fxfXEysVjhC0e-GsxEsEP_KbxJPfB94qFq4okG4vP1wphkDQZu2HImLQ-NO80Edq3KuuAcK4qAbXZh51roQzglaEL8KIixMIHjM_RbyzpF0bg8Qq-xgW7doLyIxbUNS3UzgLB5_RdQr5mIuD1hhLO9EfzfNaCaMQvacYCXvDZvw5tgngmE8M` |

`linkvector_test.go` decrypts `d` with the key above and compares the result to the plaintext.

## Journeys

Every step of journeys 1 to 3 and 5 and every owner screen with its page, route, section, table and mail kind. Admin steps name the admin tab as page and admin routes are under `/api/v1/p/patient-intake/admin/`. Page URLs follow section 19.

| Journey | Step | Page | Route | Section | Table | Mail kind |
|---|---|---|---|---|---|---|
| J1 Book | 1 | `/conditions/<slug>` | core page (GET) | `book_button` | `sbk_services` | - |
| J1 Book | 2 | `/appointments?service=&mode=` | `POST /book/hold` | `sbk_slots`, `sbk_notice` | `sbk_holds`, `sbk_cells`, `sbk_services` | - |
| J1 Book | 3 | `/appointments/details?t=` | `POST /book/details`, `POST /book/pay` | `sbk_details`, `sbk_pay` | `sbk_clients` | - |
| J1 Book | 4 | `/appointments/confirmed?t=` | cron `mail` | `sbk_confirmed` | `sbk_mail_queue` | `confirmation` |
| J2 Fill | 1 | `/p/patient-intake/start?v=1&d=` to `/intake?t=&step=1` | `GET /start` | `pti_step` | `pti_links`, `pti_people`, `pti_responses` | - |
| J2 Fill | 2 | `/intake?t=&step=N` | `POST /step` | `pti_step` | `pti_response_steps` | - |
| J2 Fill | 3 | `/intake?t=&step=N` | `POST /step` | `pti_step` | `pti_response_steps` | - |
| J2 Fill | 4 | `/intake?t=&step=N` | `POST /sign` | `pti_step` | `pti_consents`, `pti_consent_texts` | - |
| J2 Fill | 5 | `/intake/done?t=` | `POST /sign` (upkeep retries) | `pti_done` | `pti_mail_queue` | `receipt`, `staff_notice` |
| J3 Video | 1 | `/appointments?mode=video` | `POST /book/hold` | `sbk_slots` | `sbk_bookings`, `sbk_staff` | `confirmation`, `reminder` |
| J5 Return | 1 | `/appointments` | page (GET) | `sbk_notice` | `sbk_services` (`requires_mode`) | - |
| J5 Return | 2 | `/intake?t=&step=1` | `POST /unchanged` | `pti_unchanged` | `pti_responses` | - |
| Site start | 1 | any page with the button | `GET /start?f=` | `intake_cta` | `pti_forms` | - |
| Inbox | 1 | tab Inbox | `GET inbox` | admin page | `pti_responses`, `pti_people` | - |
| Open | 1 | tab Inbox | `GET responses/{id}`, `POST responses/{id}/reviewed`, `GET responses/{id}/print` | admin page | `pti_response_steps`, `pti_access_log` | - |
| Builder | 1 | tab Forms | `GET forms`, `POST forms`, `PUT forms/{id}`, `POST forms/{id}/clone`, `POST forms/{id}/publish`, `POST forms/{id}/archive`, `GET consent-texts`, `POST consent-texts` | admin page | `pti_forms`, `pti_form_versions`, `pti_consent_texts` | - |
| Readers | 1 | tab Readers | `GET readers`, `POST readers`, `DELETE readers/{user}`, `POST access-request` | admin page | `pti_readers`, `pti_access_requests` | `access_request` |
| Export | 1 | tab Inbox | `GET people/{id}/export` | admin page | `pti_people`, `pti_responses`, `pti_access_log` | - |
| Erase | 1 | tab Inbox | `POST people/{id}/erase` | admin page | `pti_people`, `pti_responses`, `pti_access_log` | - |
| Send a form | 1 | tab Send a form | `POST send` | admin page | `pti_links`, `pti_mail_queue` | `form_link` |
| Link key | 1 | tab Settings | `GET key`, `POST key/rotate`, `POST key/test` | admin page | `pti_meta` | - |
