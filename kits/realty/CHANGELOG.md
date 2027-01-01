# Changelog

## 0.1.5

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.4

Now installs `appointments` `^0.2`, the versions the registry lists today; the old range refused the kit on a fresh install. No page, form or menu changes.

## 0.1.3

Needs `subscriber-sync` 0.2 or later (range `^0.2`). No page, form or menu changes.

## 0.1.2

- The sale, rent and sold pages hold a Listing map next to the search, so the map and the List/Map
  toggle show.
- The sale, rent, sold and valuation pages and the home hero carry real copy in place of the
  "Replace this text" placeholder.

## 0.1.1

- The Properties type has the archive `/properties`, so the links that the theme makes to it (the
  breadcrumb of a property, the search hero and the not-found page) lead to a page.
- The search sections say "homes for sale", "homes to rent" and "homes sold or let", and an alert made
  with no filter is titled "All homes for sale" or the matching words, in place of "entries". This
  needs `listings` 0.16.1, which is now the lowest version the kit accepts.
- The README starts the steps after applying with the site address and the Notification email, and
  the fresh-site apply line carries the `--grant` list, so the map shows from the first apply.

## 0.1.0

First release: listings, appointments, reviews, form-alerts, crm-sync, subscriber-sync and
share-buttons, the hinata theme, the Properties, Agents and Areas content types, the Property enquiry,
Book a valuation and Contact us forms, 19 pages and a header and a footer menu. Needs a Hatamoto with
the `kit.forms` and `plugin.page-sections` features (`sdk ^0.32`).
