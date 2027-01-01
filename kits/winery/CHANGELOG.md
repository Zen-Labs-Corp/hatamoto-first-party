# Changelog

## 0.1.6

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.5

No page, form or menu changes, the same plugin and theme ranges. The
README now says the age check is a notice and not a lock, to set one currency in `cart`,
`table-booking` and the theme, and to fill in the Site address before the booking forms are used.
## 0.1.4

Now accepts `members` 0.5 (the range is `>=0.4.0 <1.0.0`). No page, form or menu changes.

## 0.1.3

Now installs `members` `^0.4`, the versions the registry lists today; the old range refused the kit on a fresh install. No page, form or menu changes.

## 0.1.2

The kit now accepts `members` 0.3.x as well as 0.2.x (`>=0.2.0 <0.4.0`), so it applies against the
current registry. `members` 0.3.0 only adds podcast feeds and the `media.read` permission; the
pages and settings the kit uses are unchanged.

## 0.1.1

Pages ship neutral default text instead of placeholders in square brackets, and Tastings and
tours says its cards appear once tastings and tours are added. The booking widget no longer sits
under the cards; bar slots are booked through a Book a tasting link to `/reserve`. Terms and Privacy
ship as stubs to replace before going live. The kit now needs `table-booking` 0.1.5
or newer. No new pages, blocks or plugins.

## 0.1.0

First release: table-booking, cart, members, event-calendar, event-tickets, reviews, form-alerts and
popups; the itadakimasu theme (0.3 or newer, with the Book a tasting button, the compact drinks list
and a footer note set on apply); Products, Experience, Private space, Menu and Booking pages content
types; 32 pages (tastings, shop, club, events, private events, gift cards and the plugin pages);
Contact and Trade enquiry forms; header menu (6 items) and footer menu (10 items); Home as the
homepage; the age check switch.
Needs members 0.2.0 or newer, cart 0.4.1 or newer and a Hatamoto release with `site.age-confirm`,
`kit.forms`, `media.private`, `kit.page-doc` and `kit.theme-settings` (`sdk ^0.36`).
