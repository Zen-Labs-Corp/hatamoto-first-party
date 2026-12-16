# Changelog

## 0.1.2

- Fix: the all-gifts CSV download always failed, because the query named the marketing column twice. The file now lists each gift's own marketing choice.

## 0.1.1

- Shorter plugin description so the plugin can be listed in the directory. No other change.

## 0.1.0

- First release: one-off, monthly, yearly and weekly gifts through Stripe Checkout, funds and entry designations with goals, UK Gift Aid declarations and export, receipts, a manage link for donors and an owner view of every gift.
- The donate form and the manage page send the donor straight to Stripe (checkout.stripe.com, billing.stripe.com). The install prompt lists them under "Sends visitors to other sites".
- An update that adds a host to that list asks the owner to confirm it again, like a new permission, before it applies.
- Requires Hatamoto v1.5.5 or later (SDK 0.33).
