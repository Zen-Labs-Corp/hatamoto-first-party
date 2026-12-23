# patient-intake

Pre-visit forms with consent and a typed signature: form builder, answers encrypted at rest, named readers, retention per form and a link in booking emails.

This version (0.1.0) is the builder: you copy a starter form, adapt it, set how long answers are kept, edit the consent texts and publish. Filling in forms comes in later versions.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Open **Plugins > Forms**.
3. On the **Forms** tab, copy a starter form (or start a new form), then edit its steps and questions. A question has one of 13 types: short text, long text, choice, several choices, yes / no, date, number, phone, email, address, scale, consent and typed signature.
4. Set **Keep answers for** and how long a completed form counts, then **Publish**. A form cannot go live until the retention period is set. Each publish is a new version; a live form keeps the version it was published with.
5. Edit the consent texts below the form list. Each save is a new version and old versions stay. The starter texts are blanks to fill in, not legal advice.

The owner can edit forms and consent texts; editors can look at the forms. A form nobody has filled in can be deleted; any other form is archived instead. The Inbox, Send a form and Readers tabs are placeholders for later versions.

## Settings

- `notify_email`: where the staff notice goes. Empty means the site admin email.
- `guardian_age`: under this age a guardian signs (12 to 21, default 16).
- `contact_phone`: shown to people who need to reach you.
- `demo_banner`: shows a "demo" banner on every form page.

## Permissions

- `db`: keeps forms, versions, consent texts and, later, people and responses in the plugin's own tables.
- `settings`: reads its own settings.
- `mail.send`: receipts, staff notices and sent form links, always as private mail; never the answers themselves.
- `data.seal`: keeps every answer and the person key encrypted at rest.
- `log`: writes errors to the host log, with ids only, never a value.

Not requested: entities.read, http.fetch, site.scripts.

## Data kept

Forms are the only data this version stores. The rows for people, answers and the rest are created by later versions, with the retention below.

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
| Readers, access requests | who may read answers | until removed |
| Access log: who, when, which response, action | accountability | 2 years |
| Mail queue: recipient, subject, body without answers | retries | until sent or 3 days |

## Limits

- 0.1.0 has no public pages (`/intake` and `/intake/done` are declared and show nothing yet), no links in booking emails, no inbox and no retention job: nothing is filled in or deleted automatically yet.
- Consent texts are blanks to fill in, not legal advice. Have yours checked by your indemnity provider or lawyer.
- Starter forms cannot go live: copy one first.
- Sealed values cannot be opened if the server secret changes.

## Build

From the repository root: `scripts/build-plugin.sh plugins/patient-intake`.

The tests that use a real database are skipped unless `PTI_TEST_DATABASE_URL` is set. Point it at a throwaway PostgreSQL with a role that is neither superuser nor allowed to create roles and may create schemas, for example `host=/tmp/pg port=5432 user=pti_t dbname=postgres` (a role created with `NOSUPERUSER`). Each test creates its own schema and drops it afterwards. Run them from `plugins/patient-intake` with `go test -count=1 -v -run 'PG' .`.

## License

Apache-2.0.
