# Changelog

## 0.1.1

Fix: the Welcome placeholder is gone from Home. Home is the theme front page (issue line, lead
story, category rows) with the members sign-up section, which kazahana 1.2.2 places after the
category rows as the sign-up band once there are posts. Every page has short starter text instead of "replace this" lines; Privacy, Terms
and Email policy still ask you to write your own before you publish. The Sign in page intro now reads
for both signing in and joining.
A site that applied 0.1.0 keeps its pages: applying 0.1.1 only adds. To match the new front page,
delete the Welcome text from Home by hand and keep the sign-up section.
Needs Hatamoto v1.5.1 or newer, members 0.1.3 or newer and kazahana 1.2.2 or newer.

## 0.1.0

First release: members, share-buttons, popups, payment-links, auto-translate, alt-text, stock-photos and
polls; the kazahana theme; an Episodes content type; 14 pages; header menu (5 items) and footer menu
(11 items); Home as the homepage and comments on posts with email sign-in.
Needs Hatamoto v1.5.1 or newer, the first release that carries `content.access`.

Known limitation: the page editor has no field for the URL of the Support us button, so the button
stays inactive until `payment-links` offers one. Put the payment link in the text block above it.

/subscribe shows the plans from members (members_pricing) instead of the email sign-up.
