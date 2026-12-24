# Changelog

## 0.2.2

- Privacy fix: a shop purchase is sent only when the buyer ticked the newsletter box at checkout (`newsletter_consent` in the cart purchase event). Any other order is skipped with no request, no queued row and no log row. Switch on the cart's **Newsletter tick** setting, or no purchase is sent.

## 0.2.1

- Shortened the description to fit the plugin directory.

## 0.2.0

- Shop purchases: with the new **Send shop purchases** setting (off by default), each paid order from the cart plugin (0.4 or later) is sent as a purchase conversion to the platforms that are switched on. The order number is the deduplication id (Google transaction ID, TikTok `event_id`, LinkedIn `eventId`), the value is the order total in the order currency, and TikTok receives the event `CompletePayment`. The buyer's email is sent hashed; an order without an email is skipped. Two optional settings, **Google Ads purchase conversion action ID** and **LinkedIn purchase conversion rule ID**, use a separate conversion for purchases. Needs SDK 0.35 (plugin events); older hosts refuse this version. New permission `events.personal`, to receive the buyer's email from the cart, so updating asks the owner to confirm. No new tables.

## 0.1.1

- Shortened the description to fit the plugin directory.

## 0.1.0

- First release.
