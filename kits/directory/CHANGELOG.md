# Changelog

## 0.1.4

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.3

Needs `subscriber-sync` 0.2 or later (range `^0.2`). No page, form or menu changes.

## 0.1.2

- Place pages show the reviews, the review form, the links to the review policy and the content
  rules, and the claim link. They come from `listings` 0.14.1; the only kit change is the ranking link on the home page.
- The featured row on the home page links "How results are ranked" (`/ranking`) while a spot exists.
- Needs `listings` 0.14.1 or later and the `hinata` theme 0.4.1 or later.

## 0.1.1

- New page Saved searches at `/alerts`, holding the `listing_alerts` section. `listings` reads the
  site address from it: without the page, "Hold this spot and pay" on Advertise answered "Payments
  are not set up on this site" even with Stripe keys saved, and saved-search mail was never sent.
  The page is in no menu; alert mail links lead to it. The kit now has 20 pages.
- Needs `listings` 0.12.1 or later and the `hinata` theme 0.4.1 or later.
- README: Stripe checkout needs the new page, and the finance and test-drive settings that the
  Listings settings page shows are not used by a directory.

## 0.1.0

First release: listings, form-alerts, subscriber-sync and share-buttons, the hinata theme, the
Place, Category and Area content types, the Enquiry, Report a problem, Contact and Advertise forms,
19 pages and a header and a footer menu. Needs a Hatamoto with the `kit.forms`,
`kit.theme-settings`, `plugin.page-sections` and `plugin.suggest-edits` features (`sdk ^0.33`) and
`listings` 0.12.0 or later.
