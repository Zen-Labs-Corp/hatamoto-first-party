# Changelog

## 0.3.1

- The patient's receipt and the staff notice now go out when the form is sent, not with the hourly upkeep. Mail that fails is tried again by the upkeep.
- A form cannot be published while a consent text it uses still has a [ ] blank; the message names the texts.
- Settings: "Test the link" shows its result next to the button.

## 0.3.0

- Inbox by appointment day: name, form and status for owner and editors; the flag count only for readers. Forms without an appointment are listed under the day they were sent in, marked "no appointment".
- Readers: the owner always reads; editors read only after the owner adds them. An editor can ask for access; the request is on the Readers tab and, when a staff notice address is set, sent there by email (no answers).
- Open, mark reviewed and a print layout (print from the browser menu). Every open, print, review, export and erase is logged with who, when and which form, never the answers; the log is kept 2 years.
- Export a person (owner): everything kept about them as readable text and JSON in a box to copy.
- Erase a person (owner), after ticking that you have checked your own duty to keep records.
- News opt-ins (owner, Settings): names and emails of people who ticked the news box.
- Hourly upkeep now also deletes answers past the form's retention period and access log entries older than 2 years.

## 0.2.0

- Booking links: a link from Bookings opens the right form, prefilled and tied to the booking.
- A refused link (expired, wrong or used up) shows one friendly page.
- Link key: the owner makes it in Settings, it is shown once, a new key keeps the old one working for 24 hours, and a pairing test says whether Bookings can open a form.
- Send a form by email: the link works for 14 days, and the email names neither the person nor the form.
- "Anything changed?" short form, set per form and valid for N months: a returning person answers "No changes" or "Something changed". A booking link gets the short form only when the birth date on it matches the earlier form; a match on email and name alone gives the full form. Earlier answers are filled in only on a sent form link, never on a booking link. Send a form never reuses a person made by an unverified booking link.
- New permission `entities.read`: reads the address of the /intake page, so a sent link points at the site. Nothing else is read.

## 0.1.0

- Install: the plugin declares its permissions, settings and tables.
- Form builder: steps and questions, reordering, preview, save a draft and publish new versions.
- 13 question types, with options, labelled scales, flags and "tell us more" on yes / no.
- Starter forms to copy and adapt; a starter itself can never go live.
- Consent texts with versions: every save is a new version, and a live form keeps the version it was published with.
- Retention gate: a form cannot be published until the owner sets how long answers are kept.
- Archive a form, or delete one nobody has filled in.
- Form pages without JavaScript: start, fill step by step, sign and a thank-you page.
- Sealed drafts: every step is saved encrypted and a person resumes by the same link for 7 days.
- Guardian signing: under the guardian age a parent or guardian fills in their step and signs.
- Consents with versions and a typed signature; the news tick is optional.
- Receipt and staff notice by email, without answers.
- A start button section for any page.
- Upkeep sends the mail queue and clears expired drafts.
