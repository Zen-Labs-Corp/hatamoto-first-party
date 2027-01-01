# Changelog

## 0.1.4

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.3

Needs Hatamoto v1.5.10 or later, as before. No plugin or theme range changes.

- The mileage filter reads "10,000 miles" to "100,000 miles", and the price filters read "Min price (£)" and "Max price (£)".
- The Finance and Used cars copy no longer says what happens when "no finance rate is set on this site", and the two "See what a monthly payment could look like" subheadlines now read "Ask us about paying monthly for any car".
- Note for the Listings settings: the finance example now needs `credit_statement`. With `credit_apr` set and no statement, no example shows.
- Pages that already exist are kept: copy the new text from `kit.json` or delete the page before re-applying.

## 0.1.2

Needs Hatamoto v1.5.10 or later: the `listings` version the registry serves needs it. The kit
applies again with `appointments` 0.2.0: its range is now `>=0.2.0 <1.0.0`, and `reviews`,
`form-alerts`, `crm-sync` and `share-buttons` accept any later 0.x version, as `listings` and
`hinata` already did. The README now says exactly where lead mail goes after applying: the kit
cannot set the Notification email or `owner_email`; the setup wizard fills an empty Notification
email with your address, Settings > Kits and `hatamoto kit apply` do not. The Used cars search box now also matches fuel, colour and year, and every word must match.
No page, form or menu
changes.

## 0.1.1

Needs Hatamoto v1.5.8 or later. Every page now starts with a title (`h1`), and all 19 pages carry
finished default copy in place of the "Replace this text" placeholders, including the legal pages
(privacy, terms, complaints, cookies and how we are paid). Home and Contact gain an Opening hours
and visiting block. The README says where the sales inbox is set: the Notification email under
Settings > General and `owner_email` in the Listings settings. Pages that already exist are kept:
on a site set up with 0.1.0, copy the new text from `kit.json` or delete a page before re-applying
to get the new version.

## 0.1.0

First release: listings, reviews, form-alerts, crm-sync, share-buttons and appointments, the hinata
theme, the Used cars content type, the Car enquiry, Finance enquiry, Part exchange and Contact us
forms, 19 pages and a header and a footer menu. Needs a Hatamoto with the `kit.forms`,
`kit.theme-settings` and `plugin.page-sections` features (`sdk ^0.33`).
