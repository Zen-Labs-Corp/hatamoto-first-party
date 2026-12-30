# Changelog

## 0.1.3

README only; no page, menu, content type, plugin range or grant changes. The kit works with agenda 0.1.3 and
event-tickets 0.8.2: the proposal form has text areas (with `agenda:site.scripts`), and a ticket checkout is capped
per connection (with `event-tickets:client.key`).

## 0.1.2

The agenda range is now ^0.1.2, so the kit installs the agenda release that is listed in the registry. No page, menu,
content type or grant changes.

## 0.1.1

README only; no page, menu, content type, plugin range or grant changes. "What the owner ticks" now lists all seven
permissions a kit cannot grant, written as plugin:permission, with `event-tickets:ui.allow:camera` (camera check-in)
added there and to both apply commands; event-tickets has three ticks of your own, not two. New notes: an editor's
first sign-in asks for the name again (Complete your profile), and on a site that already has a Header or Footer
menu or a Home page those are kept, so the 13 menu items and the conference home are added by hand. The Tickets
page is unchanged: showing the ticket types and the early bird end date there needs a newer event-tickets.

## 0.1.0

First release: agenda (0.1), event-calendar, event-tickets (0.8 or later, for sale windows and, with Stripe, company invoices),
downloads, form-alerts, subscriber-sync and share-buttons; the kyouka-suigetsu theme (0.2 line, with the
session, speaker and sponsor layouts); Sessions, Speakers and Sponsors content types (comments off); 17 pages
(agenda, my agenda, call for proposals with its edit and answer pages, tickets, venue, travel, speaker guide,
become a sponsor, meetups, code of conduct, accessibility, financial aid, FAQ, privacy and Home as the
homepage); header menu (6 items) and footer menu (7 items). No forms yet: the README lists the four to make by
hand. Needs Hatamoto with `sdk ^0.36`.
