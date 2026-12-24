# Changelog

## 0.3.0

- Votes posted from a cart review request link count as verified buyers. The summary reads "4.6 out of 5 (31 ratings, 18 verified buyers)" and the admin table has a Verified column. Ratings receives `cart.review_requested` and keeps only a hash of each link token with its product and expiry (60 days), plus the event key (based on the order number) to ignore repeats. No email, name or order details are kept. Needs SDK 0.35 (plugin events). Verified buyers also need a cart version that emits `cart.review_requested` (cart 0.4.0); with an older cart the verified count stays 0.

## 0.2.0

- Rated entries with at least **min. votes** ratings (new setting, default 3) carry a schema.org AggregateRating in their structured data, so search engines can use it where they support it (review stars appear only for some types, such as products, recipes, courses, software and events). A rating another plugin already set is kept.

## 0.1.0

- First release.
