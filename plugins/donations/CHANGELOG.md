# Changelog

## 0.1.4

More fixes from the second test pass.

- A refund of a charge that is not one of our gifts no longer fails for three days. We answer 503 only while the refund is under 10 minutes old, in case it outran the payment; after that it is recorded as a no-op and answered 200.
- A number typed in "Other amount" is always used, also when a preset amount is selected and also without script, where typing does not tick the Other option.
- The thank-you page heading is now "Thank you for your gift". The page shown for a refused gift has one heading instead of two.
- The recorded outcome of a webhook event can no longer be overwritten by a concurrent duplicate or no-op: "paid" stays "paid".

## 0.1.3

Fixes from a test pass on a fresh install.

- Gifts and manage links need the site address. Until it is set, the donate form and the manage form now say so (503) and write a log line, instead of failing with a bare 403 or mailing a link with no host in it. The owner view shows a notice while the address is missing.
- A refund that reaches us before the payment is no longer lost: we answer 503 and Stripe sends it again. A late, smaller partial refund can no longer lower the refunded amount.
- Limits per visitor: 5 new gifts and 5 manage-link requests per 10 minutes, ahead of the site-wide limits. They use the visitor key the host provides when the plugin holds the client.key permission, which this release does not ask for, so on current installs only the site-wide limits apply.
- Starting a checkout no longer renews a donor's "last gift" date; it is set when the gift is paid. Gifts and donors that never paid are deleted after 30 days. A Stripe session that is refused removes its pending gift at once.
- With Gift Aid on, the retention period is at least 4 years.
- A payment_intent id in an odd shape no longer leaves a webhook stuck on retry.
- The thank-you and manage pages carry a robots noindex tag.
- The goal bar stops at 100%. A replayed webhook can no longer overwrite the recorded outcome of the first delivery.
- The first section on the donate, thank-you and manage pages is the page's h1. A refused form keeps what the donor typed and links back with it, and the error page has basic styling. A number typed in "Other amount" is used when no amount option is chosen, and the field is described for screen readers.

## 0.1.2

- Fix: the all-gifts CSV download always failed, because the query named the marketing column twice. The file now lists each gift's own marketing choice.

## 0.1.1

- Shorter plugin description so the plugin can be listed in the directory. No other change.

## 0.1.0

- First release: one-off, monthly, yearly and weekly gifts through Stripe Checkout, funds and entry designations with goals, UK Gift Aid declarations and export, receipts, a manage link for donors and an owner view of every gift.
- The donate form and the manage page send the donor straight to Stripe (checkout.stripe.com, billing.stripe.com). The install prompt lists them under "Sends visitors to other sites".
- An update that adds a host to that list asks the owner to confirm it again, like a new permission, before it applies.
- Requires Hatamoto v1.5.5 or later (SDK 0.33).
