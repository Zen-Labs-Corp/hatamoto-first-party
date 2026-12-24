# patient-intake

Pre-visit forms with consent and a typed signature: form builder, answers encrypted at rest, named readers, retention per form and a link in booking emails.

This version (0.2.0) has the builder, the form pages, links from Bookings and sending a form by email. You copy a starter form, adapt it, set how long answers are kept, edit the consent texts and publish. A person then fills in the live form on `/intake` without JavaScript, one step at a time. Each step is saved encrypted, and the person can come back by the same link for 7 days. They sign with a typed name (a parent or guardian signs for anyone under `guardian_age`) and land on `/intake/done`. A receipt goes to the person's email address, if they gave one, and a staff notice goes to `notify_email`; neither carries the answers.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open **Plugins > Forms**.
3. On the **Forms** tab, copy a starter form (or start a new form), then edit its steps and questions. A question has one of 13 types: short text, long text, choice, several choices, yes / no, date, number, phone, email, address, scale, consent and typed signature.
4. Set **Keep answers for** and how long a completed form counts, then **Publish**. A form cannot go live until the retention period is set. Each publish is a new version; a live form keeps the version it was published with.
5. Edit the consent texts below the form list. Each save is a new version and old versions stay. The starter texts are blanks to fill in, not legal advice. A form cannot be published while a text it uses still has a [ ] blank.

### Link key

1. On the **Settings** tab (owner only), choose **Make a key**. The full key is shown once; copy it.
2. Paste it into **Bookings > Settings > Form link key**.
3. Choose **Test the link** to see whether a link from Bookings has opened a form.

A new key keeps the old one working for 24 hours. If the server secret changes, make a new key and paste it into Bookings again.

### Send a form

On the **Send a form** tab pick a live form, enter an email address and a name, and choose **Send**. The link works for 14 days. The email says only that the team sent a form; it names neither the person nor the form. Set the site address first.

### Short form

On a form, tick **Ask returning people "anything changed?"**. A returning person within the "valid for" months answers "No changes" or "Something changed". On a form you sent, "Something changed" fills in the earlier answers.

A link from Bookings does not prove who opens it, so it is trusted only when the birth date on it matches the person's earlier form. Otherwise the person gets the full form, with no "Welcome back". Even then, "Something changed" on a booking link opens an empty form: earlier answers are never copied into a page opened from a booking link. Turn on the birth-date question in Bookings to give returning people the "No changes" short form. A link you send from **Send a form** always counts, because you chose the person; a person made by an unverified booking link is never matched by it.

### Put the form on the site

1. Add the `intake_cta` section to a page. Its content `form` is the form's slug; `label` and `note` are optional. It shows a button that starts the form.
2. Turn on site start for the form. Until then the button leads to a "This form is not open" page.
3. Create the pages `/intake` and `/intake/done` (kit schema intake-page). A block with the anchor `patient-intake` marks where the form goes; without one the form is added at the end of the page.

The owner can edit forms and consent texts; editors can look at the forms. A form nobody has filled in can be deleted; any other form is archived instead.

### Read forms

The **Inbox** tab lists the forms of one day, by appointment day, with the arrows to move between days. A form without an appointment is listed under the day it was sent in and marked "no appointment". Owner and editors see name, form and status; the flag count and the answers are for readers only.

The owner always reads. An editor reads only after the owner adds them on the **Readers** tab. An editor who is not a reader can choose **Ask the owner for access**; the owner sees the request on the Readers tab and can add the person or dismiss it. The plugin cannot see user names, so readers and the access log show user ids.

**Open** shows the answers; **Mark reviewed** records who reviewed the form first. **Print layout** shows a clean page; print it from the browser menu. Every open, print, review, export and erase is logged with who, when and which form, never the answers.

### Export or erase a person

Only the owner can do this, from an opened form. **Export person** shows everything kept about the person as readable text and as JSON in boxes to copy; nothing is downloaded or sent. **Erase person** needs a tick that you have checked your own duty to keep records for this person; the plugin cannot judge it. The access log keeps that it happened, not what was kept.

### News opt-ins

In **Settings** the owner sees the names and emails of people who ticked the news box on their latest form, in a box to copy. Answers are never in it.

## Settings

- `notify_email`: where the staff notice and access requests go. Empty means no mail for either.
- `guardian_age`: under this age a guardian signs (12 to 21, default 16).
- `contact_phone`: shown to people who need to reach you.
- `demo_banner`: shows a "demo" banner on every form page.

## Permissions

- `db`: keeps forms, versions, consent texts and, later, people and responses in the plugin's own tables.
- `settings`: reads its own settings.
- `mail.send`: receipts, staff notices, access requests and sent form links, always as private mail; never the answers themselves.
- `data.seal`: keeps every answer and the person key encrypted at rest.
- `log`: writes errors to the host log, with ids only, never a value.
- `entities.read`: reads the address of the /intake page, so a sent form link in an email points at the site. Nothing else is read.

Not requested: http.fetch, site.scripts.

## Data kept

This is everything the plugin stores, with the retention below. Answers are sealed per step and never appear in a URL, a log line or a mail.

| Field | Why | Kept |
|---|---|---|
| Form definitions and versions | which questions were asked | until the form is deleted; versions referenced by a response stay while it does |
| Consent texts with versions | which wording a person agreed to | while any consent references the version |
| Person: name, email | match a person to their forms, send receipts | until their last response and consent are gone |
| Person: email key, birth-date key (keyed hashes) | tell family members apart, "anything changed?" | same as the person |
| Answers (sealed per step) | the pre-visit information | the form's retention period (required, set by the owner), counted from the later of submit time and appointment time |
| Drafts (sealed per step) | resume within 7 days | 7 days after the last save |
| Consents: version, time, typed name, guardian name | proof of consent | as long as the response |
| Links: token hash, expiry | open and resume a form | until expiry |
| Sent links: token hash | a form sent by email | 14 days |
| Mail queue: the sent-form email, with its link, until it goes out | send the email | until sent; a failed one is dropped after 3 days |
| Link key (sealed), previous key (24 hours), pairing mark (form name, last open time) | open links from Bookings | the key until replaced; the previous key 24 hours |
| Readers, access requests | who may read answers | until removed |
| Access log: who (user id), when, which response or person, action (open, print, review, export, erase); never the answers | accountability | 2 years, also after the response or person is erased |
| Mail queue: recipient, subject, body without answers | retries | until sent or 3 days. It has no person column, so mail is matched to a person by address: export and erase skip it when another person shares that address, and it then goes out or expires by itself |

## Limits

- There is no SMS: links go by email only.
- Pairing is per site, not at host level.
- Receipts and staff notices go out when the form is sent. The hourly upkeep sends the rest of the mail queue, retries failed mail and deletes expired drafts, links, answers past retention, access log entries over 2 years and people with nothing left, 500 rows at a time per job.
- The plugin cannot see user names: readers and the access log show user ids.
- Export is a box to copy, not a file.
- A signature is a typed name; there is no drawn signature and no file upload.
- A request body over 1 MiB gets the host's own error page.
- The plugin does not style its markup: your theme does.
- Consent texts are blanks to fill in, not legal advice. Have yours checked by your indemnity provider or lawyer.
- Starter forms cannot go live: copy one first.
- Sealed values cannot be opened if the server secret changes.

## Build

From the repository root: `scripts/build-plugin.sh plugins/patient-intake`.

The tests that use a real database are skipped unless `PTI_TEST_DATABASE_URL` is set. Point it at a throwaway PostgreSQL with a role that is neither superuser nor allowed to create roles and may create schemas, for example `host=/tmp/pg port=5432 user=pti_t dbname=postgres` (a role created with `NOSUPERUSER`). Each test creates its own schema and drops it afterwards. Run them from `plugins/patient-intake` with `go test -count=1 -v -run 'PG' .`.

## License

Apache-2.0.
