# Changelog

## 0.1.5

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.4

Now accepts `members` 0.5 (the range is `>=0.4.0 <1.0.0`). No page, form or menu changes.

## 0.1.3

Now installs `members` `^0.4`, the versions the registry lists today; the old range refused the kit on a fresh install. No page, form or menu changes.

## 0.1.2

Needs `event-tickets` 0.8.1 and the `omotenashi` theme 0.3.1, which fix repeat free bookings, the cap on free
bookings, the stepper focus and the skip link found by the QA run. The three enquiry forms now accept 10
submissions per hour from one visitor. The group visit form tells people not to give children's names or
medical details. The Accessibility statement has a starter text to edit. The Data kept table in the README is
complete (unsubscribe list, Gift Aid declarations, mail log, browser and page address on form entries).

## 0.1.1

Found by the fresh-install proof. The Tickets page now carries the Book a time widget (the kit asks for
`kit.page-doc`), so visitors can pick a day and time on a fresh site; before, the page held only a text block and
the widget had to be added by hand. The Terms page is now at `/terms-of-sale`, the address the shop checkout links
to; it was a 404 from every checkout. The footer link follows. To take a ticketed exhibition's bookings, add the
Book a time widget to that exhibition's page in the page builder.

## 0.1.0

First release: event-tickets, event-calendar, members, donations, cart, form-alerts and share-buttons, the
omotenashi theme, the Exhibitions, Collection objects, Makers, Appeals, Admission, Products and Museum pages
content types, the School and group visit enquiry, Venue hire enquiry and Volunteer application forms, 29
pages and a header and a footer menu. Needs a Hatamoto with the `kit.forms` feature (`sdk ^0.36`).
