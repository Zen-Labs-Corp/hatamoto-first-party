# Changelog

## 0.1.7

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.6

Now installs `event-tickets` `^0.8`, the versions the registry lists today; the old range refused the kit on a fresh install. No page, form or menu changes.

## 0.1.5

The kit now installs event-tickets 0.7.4 or later, which limits the open unpaid holds even when `client.key` is not
ticked. Tick `client.key` (Settings > Plugins > Event tickets > Permissions) for the stronger per-connection cap; a kit
cannot grant that permission. The README says so. No page, form or content type changes.

## 0.1.4

The kit now installs event-tickets 0.7.3 or later, which caps the unpaid bookings one visitor connection and one
network can hold (2 bookings and 8 places, 6 and 24 by default) when you tick its new `client.key` permission. The
README lists that permission and the hold cap settings. A site set up with 0.1.3 keeps its pages: see the README, Updating an existing site.

## 0.1.3

The kit now installs event-tickets 0.7.2 or later and the yuugen theme 0.3.2 or later, which carry the fixes this release relies on.

Each starter page (Private tours, Reviews, About, FAQ, Meeting points, Contact, Booking terms, Cancellation policy
and Privacy) now starts with one main heading (h1) instead of a second-level one, and the FAQ questions sit under it. The h1 is a
Heading element of the page (level 1), not text inside a text block, so editing a block's text keeps it.
The private tour enquiry form says "Enter a group size of 1 or more" when the group size is below 1. The README tells
you to set HATAMOTO_TRUSTED_PROXIES behind a proxy (otherwise every visitor shares one rate limit) and to save a new
tour's schedule before its price categories. A site set up with 0.1.2 or earlier keeps its pages and form: see the
README, Updating an existing site.

## 0.1.2

New sites get two sample tours, Sample tour: old town walk and Sample tour: food tasting, whose page already holds the
Book a time widget, so a tour can be booked without a page builder step once you set its times. Tours you add yourself
still start empty: drop Book a time on them in the builder. The Tours content type no longer requires a Summary (a kit
can create a tour only without field values). The widget still needs your builder.island tick for event-tickets. The
kit now needs Hatamoto with sdk ^0.36 and the kit.page-doc feature. A site set up with 0.1.0 or 0.1.1 keeps a required Summary:
see the README, Updating an existing site, before applying 0.1.2.

## 0.1.1

New sites get a live enquiry form, Private tour enquiry (name, email, phone, preferred date, group size and
message), on the Private tours page in place of the placeholder text. A site set up with 0.1.0 gets the form
too, but you place `[form slug="private-tour"]` on the page by hand. The kit now needs Hatamoto with sdk ^0.33
(kit forms). The README tells you to grant builder.island to event-tickets before the Book a time widget works,
and to tick it on the plugin's Permissions tab after applying, and counts 10 pages plus the Tours and Guides
lists.

## 0.1.0

First release. Sets a site up for a tour operator: event-tickets 0.7 (times with places, booking, online cancel and
change, the Times board), reviews, form-alerts and share-buttons, the yuugen theme 0.3 or later made active, the Tours
and Guides content types, 10 pages and a header and a footer menu. Needs Hatamoto with sdk ^0.30.
