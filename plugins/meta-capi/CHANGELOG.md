# Changelog

## 0.2.2

- Privacy fix: a `Purchase` event is sent only when the buyer ticked the newsletter box at checkout (`newsletter_consent` in the cart purchase event). Any other order is skipped with no request and no delivery row. Switch on the cart's **Newsletter tick** setting, or no purchase is sent.

## 0.2.1

- Shortened the description to fit the plugin directory.

## 0.2.0

- Sends a `Purchase` event for each paid shop order (new setting **Send shop purchases**, off by default). It carries the order total, the currency and the buyer's hashed email; the event ID is the order number, so a browser pixel Purchase with the same ID is deduplicated. Needs SDK 0.35 (plugin events) and the cart plugin 0.4. New permission `events.personal`, to receive the buyer's email. The README shows the GTM setup for the matching event ID.

## 0.1.0

- First release.
