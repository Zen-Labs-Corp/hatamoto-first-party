# Changelog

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
