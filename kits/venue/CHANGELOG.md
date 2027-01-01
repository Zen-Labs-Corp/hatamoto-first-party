# Changelog

## 0.1.2

Needs Hatamoto 1.5.12 or newer (`kit.plugin-settings`, `forms.autocomplete`) and `quotes` 0.5.7 or newer. The kit sets the `quotes` settings `resource_type` (`space`), `units_label` (`Guests`) and `tour_page` (`/viewings`), so dates are on right after applying and the README no longer asks for them by hand. The name, email and phone fields of the Enquiry, Brochure and Contact forms carry autofill tokens on new sites: forms that already exist keep their fields.

## 0.1.1

Viewings and Thank you use the appointments booking button instead of the embedded scheduler, so
they work without the `site.scripts` tick; the Viewings page always links to Enquire, and shows the
booking button once a link is set. On fresh applies only, the enquiry confirmation mail no longer
prints bare page paths and package cards show prices in GBP by default. Existing sites keep their
old text and make these edits by hand (see Updating in the README). Needs `quotes` 0.5.4 or newer and `yuugen` 0.4.2 or newer. The README puts the
dates setup (`resource_type`, `units_label`) first.

## 0.1.0

First release: quotes 0.5.2 (dates, holds, date prices and templates), appointments, event-calendar,
reviews, form-alerts and payment-links; the yuugen theme (0.4.1 or newer); Spaces, Packages and Real
weddings content types; three forms (enquiry, brochure, contact) with the enquiry date, guests and
space filled in from Check a date; 20 pages; header menu (8 items) and footer menu (8 items); Home as
the homepage. Needs Hatamoto with the `kit.forms`, `forms.prefill` and `plugin.page-sections`
features (`sdk ^0.36`).
