# Changelog

## 0.1.1

Needs cart 0.1.1. The product summary is a plain-text box (it opened the rich-text editor, so pages showed `<p>` tags), and product structured data carries the shop currency. Summaries saved with tags before this version still show them on the product page until they are saved again.

## 0.1.0

First release: cart, reviews, social-feeds, subscriber-sync, popups and form-alerts; the ichi-go-ichi-e theme;
a Products content type (`/products/{slug}`, archive at `/shop`); 13 pages (home with a new-in grid, category
tiles and reviews, cart, checkout, order, delivery, visit, about, contact, trade, FAQ and the legal pages);
header menu (5 items) and footer menu (7 items); Home as the homepage.
The cart, checkout and order pages carry the cart plugin's anchor block, so the cart plugin fills them.
Needs Hatamoto v1.4.7 or newer. On a Hatamoto older than v1.5.0, leave the popups site.scripts tick off:
ticking it stops the apply.
