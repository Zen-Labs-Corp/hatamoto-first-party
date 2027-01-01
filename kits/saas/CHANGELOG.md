# Changelog

## 0.1.4

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.3

Waitlist and Book a demo get a separate, unticked "Share my email with advertising partners to measure ads" box (`ads_consent`). The README now points the ads-conversions consent field at it instead of the product news box.

The Changelog type stores its summary as `excerpt` (title still "Summary"; entries saved with `summary` keep working through an alias), so the RSS and Atom items carry text instead of an empty body.

README step 12 says that a kit applied on the command line leaves the form notification address empty and where to set it.

## 0.1.2

Now installs `kyouka-suigetsu` `^0.2`, the versions the registry lists today; the old range refused the kit on a fresh install. No page, form or menu changes.

## 0.1.1

The product-news box on the Waitlist and Book a demo forms is a plain optional checkbox (it was a consent field, which core makes mandatory, so nobody could submit without ticking it).

Requires appointments ^0.2 (0.2.0 is the line the registry now serves; with ^0.1 the kit could not be applied).

## 0.1.0

First release: appointments, crm-sync, subscriber-sync (0.2), form-alerts, ads-conversions (0.2) and popups; the
kyouka-suigetsu theme (0.1 line); Features, Customers and Changelog content types (the Changelog has an RSS and
Atom feed, comments hidden); three forms (Waitlist, Book a demo, Contact); 11 pages; header menu (6 items) and
footer menu (11 items); Home as the homepage. Needs Hatamoto with the `kit.forms` and `schema.feed` features
(`sdk ^0.35`).
