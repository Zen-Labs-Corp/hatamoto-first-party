# Changelog

## 0.1.3

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.2

service-booking 0.3.0: video appointments, discreet messages, a form link, date of birth and team credential fields (all off by default). Needs a host with SDK 0.36.

## 0.1.1

The header button reads "Get a quote" and leads to the quote request page (hearth `header_cta_label` and
`header_cta_url`), where it showed the theme default "Book a first call". The README owner steps start with
the phone number in Settings > Business details. It now also needs the `kit.theme-settings` feature.

## 0.1.0

First release: quotes, service-booking 0.2, reviews, form-alerts and popups; the hearth theme; Services,
Team, Booking pages, Service areas and Projects content types; three forms (quote request, call me
back, contact); 21 pages (booking pages nested under Book); header menu (7 items) and footer menu
(7 items); Home as the homepage. Needs Hatamoto with the `kit.forms` feature (`sdk ^0.33`) and
hearth 2.0.
