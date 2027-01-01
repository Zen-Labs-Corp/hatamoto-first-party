# Changelog

## 0.1.3

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.2

Now accepts `members` 0.5 (the range is `>=0.4.4 <1.0.0`). No page, form or menu changes.

## 0.1.1

README: set `PUBLIC_BASE_URL` for the page cache, the access log keeps IP address and user agent, the email
log keeps no form body, no category named Events, clear the podcast funding link. The six forms now allow 10
submissions per hour per visitor. The home Plan your visit band has an address and a parking note to replace.
Event-calendar range is `^0.9.3`. No other change.

## 0.1.0

First release: donations, event-calendar, event-tickets, members, subscriber-sync, popups and
share-buttons, the omotenashi theme (0.3.2 or a later 0.3 release), the Sermons, Sermon series, Groups, Notices and
Nested pages content types, six forms, 28 pages and a header and a footer menu. Needs a Hatamoto with
the `kit.forms` and `forms.prefill` features (`sdk ^0.36`).
