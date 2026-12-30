# Changelog

## 0.4.4

The README's star ratings step says the theme places the form from ichi-go-ichi-e 0.3.1. No page, form, menu or range changes.

## 0.4.3

Now accepts `members` 0.5 (the range is `>=0.4.0 <1.0.0`). The README names the new `client.key` tick. No page, form or menu changes.

## 0.4.2

Now installs `members` `^0.4`, the versions the registry lists today; the old range refused the kit on a fresh install. No page, form or menu changes.

## 0.4.1

Adds the Enrol page (`/enrol`), which the `members` plugin fills for course sign-ups. It stays empty until a site turns courses on, which needs members 0.1.9 or newer (the range is `^0.1.9`). On a site that applied 0.4.0, apply the kit again: the page is added and nothing else changes.

## 0.4.0

Needs cart 0.4.1 (`^0.4.1`), ratings 0.3 (`^0.3.0`) and subscriber-sync 0.2.1 (`^0.2.1`), and adds the `members` plugin (`^0.1`) for email sign-in, levels and member prices. Adds the Sign in (`/signin`), Join (`/subscribe`) and Welcome (`/welcome`) pages the plugin needs, puts the members account block on the Your account page above the cart's orders, and adds an Account item to the header menu. The kit has 8 plugins and 22 pages. The cart permissions line adds `access.read` and `access.identity`, and the README lists the members permissions.

The README has new steps for membership levels (with a free Friends level as an example), member prices, the Stripe customer switch and the purchase connections in `ads-conversions`, `meta-capi` and `subscriber-sync` (all off until you switch them on). The `members` plugin does not share identity yet, so order history on the account page and the Stripe customer per member need a later `members` version; the README says so.

On a site that applied 0.3, update the plugins, then apply the kit again: the three new pages are added. The Account menu item and the members block on the account page go in by hand.

## 0.3.1

Needs `subscriber-sync` 0.2 or later (range `^0.2`). No page, form or menu changes.

## 0.3.0

Needs cart 0.3 (cart `^0.3.0`) and a Hatamoto with private media folders (`requires` gains `media.private`, `sdk ^0.33`). Adds the Gift card page (`/gift-card`) and a Gift card balance item in the footer menu, and the README steps for downloads, gift cards, reminder and alert texts and the `charge.refunded` Stripe event. The cart permissions line now lists `media.read`, `media.private` and the `checkout.stripe.com` redirect host. The kit has 7 plugins and 18 pages.

On a site that applied 0.2, update the plugins, then apply the kit again: the pages that are missing are added. The footer menu item goes in by hand.

Also adds the two pages the cart plugin needs for checkout reminders and back in stock emails: `/unsubscribe` and `/alert`. Each carries the cart anchor block.

## 0.2.0

Needs cart 0.2 and ratings 0.2. Adds the `ratings` plugin and a Collections item in the header menu after Shop, and documents the Find your orders page (`/orders`) and the Collections page (`/collections`) that the kit already carried. The cart plugin fills both pages through its anchor block: it shows the order lookup form, lists the collections and shows one for `?c=<slug>`. The kit has 7 plugins and 15 pages. The Products type is unchanged.

The README lists the new setup steps: variants, collections, discounts, the tax table, Shop / Emails, the order lookup page and star ratings. Ratings are off for products until you add `product` to the entity types in the plugin's settings (a kit cannot set plugin settings). The theme range stays `>=0.2.0 <0.4.0`: it covers the 0.2 restyle and 0.3.

On a site that applied 0.1, apply the kit again after updating the plugins: it adds any of the two pages that are missing and keeps everything else. The new menu item goes in by hand.

## 0.1.2

Accepts the ichi-go-ichi-e theme 0.2 and 0.3 (the range was ^0.1, which no listed theme satisfies, so the kit could not be applied). The registry lists one version of a theme, so the range spans the releases that exist and moves up with the kit. The 0.2 theme restyles the shop; it works with the cart 0.1 plugin and shows its extra blocks once the cart plugin that has them is installed.

## 0.1.1

Needs cart 0.1.1. The product summary is a plain-text box (it opened the rich-text editor, so pages showed `<p>` tags), and product structured data carries the shop currency. Summaries saved with tags before this version still show them on the product page until they are saved again.

Kit apply does not change a content type that already exists. A shop that applied 0.1.0 keeps the rich-text Summary field on its Products type: switch it to a plain text box in the content type settings, or keep it (the cart cleans the tags out of structured data, the feed and product cards).

## 0.1.0

First release: cart, reviews, social-feeds, subscriber-sync, popups and form-alerts; the ichi-go-ichi-e theme;
a Products content type (`/products/{slug}`, archive at `/shop`); 13 pages (home with a new-in grid, category
tiles and reviews, cart, checkout, order, delivery, visit, about, contact, trade, FAQ and the legal pages);
header menu (5 items) and footer menu (7 items); Home as the homepage.
The cart, checkout and order pages carry the cart plugin's anchor block, so the cart plugin fills them.
Needs Hatamoto v1.4.7 or newer. On a Hatamoto older than v1.5.0, leave the popups site.scripts tick off:
ticking it stops the apply.
