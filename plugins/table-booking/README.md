# table-booking

Table and experience booking with deposits or card guarantees, private-space enquiries, gift cards and menus with diet tags, paid through your own Stripe.

Status: scaffold. The shared names (content types, sections, page paths, routes, settings, data model) are fixed in [CONTRACT.md](CONTRACT.md); the booking features arrive in later releases.

## Use

1. Install the plugin from Admin > Settings > Plugins.
2. Grant the permissions it asks for.

## Permissions

- `entities.read`: reads menu, experience and private space entries.
- `db`: keeps its own tables in its own schema (`plugin_table_booking`).
- `settings`: reads its own settings.
- `http.fetch` (only `api.stripe.com`): Stripe Checkout, PaymentIntents and refunds with your own Stripe account.
- `mail.send`: guest confirmations and reminders, owner notices.
- `log`: writes its own log lines.
- `data.seal`: seals dietary notes at rest.
- `builder.data`: offers menu items to the page builder.

It also reads the `stripe-signature` request header, to verify Stripe webhooks.

## Page paths

This plugin's own pages (not shared with other booking plugins, so they can be installed side by side): `/reserve`, `/reserve/details`, `/reserve/confirmed`, `/my-reservation`, `/enquire`, `/enquire/sent`, `/gift-cards`, `/gift-cards/thanks`, `/gift-cards/balance`, `/gift-card`.

## Build

From the repository root: `scripts/build-plugin.sh plugins/table-booking`.

## License

Apache-2.0.
