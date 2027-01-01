# Changelog

## 0.5.7

- The Notify email setting accepts an empty value when a kit sets other settings of the plugin. It is checked as an address (one @, no spaces) instead of with the email format, which rejected the empty default. The permissions are unchanged.

## 0.5.6

- Accessibility: "Past" and "Closed" days in the month calendar use the page text colour, not grey, so they meet the 4.5:1 contrast minimum on light and dark pages. The permissions are unchanged.

## 0.5.5

- Fix: a deposit paid on a quote version that was replaced by a newer one no longer accepts the job at the old price. The payment is not marked paid and the owner gets a mail to refund it.
- The owner's deposit mail names the quote version.

## 0.5.4

Fixes from a load, security and accessibility test.

- Public date pages and structured data reuse the settings, spaces and month data for 10 seconds per plugin instance (fewer database calls under load) and show "could not load" instead of dropping the calendar.
- Up to 8 plugin instances.
- The date check reads the whole month.
- Sending a new quote version closes the open Stripe Checkout sessions of older versions.
- One owner mail per quote question in 10 minutes and at most 20 per hour site-wide; questions are always stored.
- A deposit for a lost date sends one owner mail.
- Calendar day links name the date, space and state, month links name the space, skip links sit between calendars, past days read "Past", and calendar links keep the guest count.
- A resource with no capacity no longer passes any headcount, notes use the lowercase units label, and the select is labelled with the resource type.
- The quote page has a date-and-space heading, a header row, "quantity x price" on multi-unit lines, name autocomplete and "Accept and secure the date" while a date is held.

## 0.5.3

Fixes from a fresh-install test.

- Sending a quote offers "Hold this date for N days" when the request asked for a date and a space and holds none yet; the box starts ticked when `hold_on_send` is on.
- An exclusive-use space shows as booked, held or closed on the date check and the calendars when a space it covers is, and no longer offers "Enquire about this date".
- After a date check the calendars open on the month of that date.
- The price table covers the next 12 months and says when no prices are published yet.
- The paid-deposit line on the quote page no longer says a receipt was sent.
