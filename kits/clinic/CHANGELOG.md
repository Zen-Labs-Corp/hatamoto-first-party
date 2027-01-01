# Changelog

## 0.1.3

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.2

Needs `subscriber-sync` 0.2 or later (range `^0.2`). No page, form or menu changes.

## 0.1.1

Summary fields on treatments and conditions are plain text with a 300 character limit, and the treatment price note is limited to 120,
so they edit in a plain box and the public pages no longer show literal tags. README: the "Needs a
test visit" choice means the first visit or assessment, and the pasted link key is only checked by
Test the link.

## 0.1.0

First release: service-booking, patient-intake, reviews, form-alerts, subscriber-sync and popups;
the ikigai theme (0.4 or newer); Treatments, Practitioners, Conditions, Booking pages and Form pages
content types; 18 pages; a contact form (needs a host with `kit.forms`); header menu (6 items) and
footer menu (8 items); Home as the homepage. reviews is installed and placed on no page.
