# Changelog

## 0.1.4

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.3

The consultation consent box now links the Privacy page, so the consent wording stored with each submission
includes the link. Privacy placeholder and README now describe the privacy behaviour of Hatamoto 1.5.12 and
later: the stored consultation and newsletter requests keep no IP address, user agent or referrer, each records
the exact consent wording ticked, Hatamoto's own request log does not carry the IP address or user agent for
them, and the mail log masks addresses. On earlier versions the stored request still keeps the user agent and
referrer, no consent wording is recorded, and the request log and mail log still show the IP address and browser
or full addresses. A proxy or web server in front of Hatamoto keeps its own log either way. If
your site already applied the kit, applying it again keeps your existing Privacy page and Consultation form, so
copy the new Privacy text and add the `/privacy` link to the consent box by hand.

## 0.1.2

Needs `murasaki` 0.5.1 or newer. Consultation form: in step 2 the consent box now comes before "How did you
hear about us?", its sentence carries no link, and a line before it points to the Privacy page, which the page
intro links. The Book page reads correctly before a scheduler link is set and says the booking link opens in a
new tab. The Privacy placeholder states that the server request log keeps IP addresses and that emailed copies
stay in the mailbox. README: which form-alerts fields to send (or values off), that notification mails outlive
the 90-day deletion, and that people need Public profile ticked, a list of practice areas and the URL pattern
set first.

If your site applied 0.1.0 or 0.1.1, applying the kit again keeps your existing Privacy page and Consultation
form, so make four edits by hand: replace the Privacy page text with the new retention wording, remove the link
from the consent label on the consultation form, add the new Privacy note line before the consent box, and move
the consent box above "How did you hear about us".

## 0.1.1

Contact page: the office address is now an address object (`street`), so the address block shows on /contact
instead of rendering empty. The consultation form's conflict-check help and client-relationship notice and the
book page's checkout sentence are now placeholder text in square brackets for the owner to adapt.

## 0.1.0

First release: appointments (0.2), form-alerts, subscriber-sync (0.2), reviews, popups and share-buttons; the
murasaki theme (0.5 or newer in the 0.x line) with its header button set to Book a consultation; a Services
content type (comments hidden); two forms (Consultation, Newsletter); 15 pages; header menu (7 items) and footer
menu (7 items); Home as the homepage. Needs Hatamoto with the `kit.forms` and `kit.theme-settings` features
(`sdk ^0.35`).
