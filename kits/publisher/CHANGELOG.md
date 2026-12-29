# Changelog

## 0.1.6

Now accepts `members` 0.5 (the range is `>=0.4.0 <1.0.0`). The README names the new `client.key` tick. No page, form or menu changes.

## 0.1.5

Now installs `members` `^0.4`, the versions the registry lists today; the old range refused the kit on a fresh install. No page, form or menu changes.

## 0.1.4

Adds the Enrol page (`/enrol`), which the members plugin fills for course sign-ups. It stays empty
until a site turns courses on. Needs members 0.1.9 or newer (the range is `^0.1.9`). Applying 0.1.4 on a site that
applied 0.1.3 adds the page and keeps your pages and menus.

## 0.1.3

The kit turns on the kazahana "Sign in and account links" setting: the header shows Sign in, the
Subscribe button goes to /subscribe, and the footer gets Sign in and Account from the theme (the
kit's own footer Account item is gone). Every page except Home opens with its title as the page
heading, and Authors lists the names of every author with a public profile.
A site that applied 0.1.2: update Hatamoto to v1.5.8 first. Applying 0.1.3 turns the setting on
unless you already set it and keeps your pages and menus; see the README for the by-hand steps.
Needs Hatamoto v1.5.8 or newer, members 0.1.4 or newer and kazahana 1.3.0 or newer.

## 0.1.2

For kazahana 1.3.0. The header menu no longer has a Subscribe item: the theme draws its own
Subscribe button. A new Start here menu fills the theme's Start here list on the front page; it
links the kit's own pages until you point it at your best posts. About, Start here, Authors,
Recommendations and Support us have new starter text in sections, and the Support us button reads
"Send a tip".
A site that applied 0.1.1: update members to 0.1.4 and kazahana to 1.3.0 first. Applying 0.1.2
then adds the Start here menu and keeps everything else. To match, remove the Subscribe item from
the header menu and copy the new page texts in by hand if you want them. Sign in, Account and Save
for later need the kazahana members links turned on; turn the drop cap off in the theme
settings for the default look (README, After applying).
Needs Hatamoto v1.5.1 or newer, members 0.1.4 or newer and kazahana 1.3.0 or newer.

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
