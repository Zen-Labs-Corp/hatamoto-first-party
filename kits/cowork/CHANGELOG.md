# Changelog

## 0.1.3

Form fields that hold a name, email address or organisation now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`), which it already needed for `kit.plugin-settings`. No page, content type or menu changes.

## 0.1.2

Needs Hatamoto 1.5.12 or newer (`kit.plugin-settings`). The kit sets the Class booking terms page path to `/house-rules`, so that README step is gone. A value you changed by hand is kept.

## 0.1.1

- Update `kasumi` to 0.2.5 (the range is `>=0.2.4`): the Locations page lists every location (it showed only the first),
  the room hold page works with a mouse, and the pricing table no longer needs a sideways scroll on a phone.
- The Privacy page text says the site's email log keeps sign-in and booking emails for 30 days.
- README: switch off Stripe adaptive pricing, Theme > Colour preset needs `kasumi` 0.2.5.
- Use with `class-booking` 0.1.12 or later (Front desk lists desk days, room hours "of N" is right
  after a cancel, receipts name the room).

## 0.1.0

First release: class-booking (day passes, meeting rooms by the hour, plans with included hours),
appointments, event-calendar, event-tickets, reviews, form-alerts and subscriber-sync, the kasumi
theme (0.2 or a later 0.x release), the Spaces, Locations and Booking pages content types, the
Office enquiry form, 19 pages and a header and a footer menu. Needs a Hatamoto with the `kit.forms`
feature (`sdk ^0.36`).

Plugin ranges: `class-booking` `^0.1` and `kasumi` `>=0.2.0 <1.0.0`. Update `class-booking` to 0.1.11
or later and `kasumi` to 0.2.4 or later first, or the day pass, meeting rooms and the space and
location sections stay empty.
