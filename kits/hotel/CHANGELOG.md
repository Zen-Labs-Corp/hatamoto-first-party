# Changelog

## 0.1.6

The sdk range is now ^0.35, matching subscriber-sync 0.2.1, which the kit installs. No page, form or menu changes.

## 0.1.5

The stay-booking range is now >=0.2.1 <0.4, so the kit applies with stay-booking 0.2.1 and with 0.3.x. The yuugen range is unchanged. No page, form or menu changes.

## 0.1.4

Needs `subscriber-sync` 0.2 or later (range `^0.2`). No page, form or menu changes.

## 0.1.3

The yuugen theme range is now >=0.3.0 <1.0.0, so the kit installs the current yuugen (0.3.0); ^0.1 matched no published release. No page or menu changes.

## 0.1.2

Needs stay-booking 0.2 (pay at hotel without Stripe keys, the check-in link on the confirmation
page, rooms appear when they are created). Needs Hatamoto v1.4.7 or newer.

## 0.1.1

Fix: the Stay pages content type declared no `properties`, so Hatamoto refused to apply the kit.
On a fresh site, reviews, form-alerts, subscriber-sync and popups are now installed with their
permissions granted. `site.scripts` for popups stays off: Hatamoto does not grant it to a community
package, so popups cannot add its script until it is treated as first-party.
Plugins already installed by a 0.1.0 apply that stopped part-way keep their permissions as they are:
grant them on the Permissions tab of the plugin's page (reviews, form-alerts, subscriber-sync and
popups; stay-booking already had its permissions).
Needs Hatamoto v1.4.7 or newer.

## 0.1.0

First release: stay-booking, reviews, form-alerts, subscriber-sync and popups; the yuugen theme;
Rooms, Offers and Stay pages content types; 18 pages (booking and check-in pages nested under Book and Check in,
home page with room and offer cards); header menu (6 items) and footer menu (8 items); Home as the homepage.
Needs Hatamoto v1.4.7 or newer.
