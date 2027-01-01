# charity kit

Sets a site up for a small charity: donations through Stripe, appeals, volunteer roles and impact
reports. It uses the `donations`, `form-alerts`, `subscriber-sync`, `share-buttons` and `popups`
plugins, the `omotenashi` theme, five content types, three forms, 17 pages and a header and a footer
menu. It needs a Hatamoto with the `kit.forms` feature (`sdk ^0.33`). Plugin details:
[donations](../../plugins/donations/README.md), [form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[share-buttons](../../plugins/share-buttons/README.md), [popups](../../plugins/popups/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content types Causes (`cause`), addressed as `/causes/<slug>`, Campaigns (`campaign`), as
  `/campaigns/<slug>`, Impact reports (`report`), as `/impact/<slug>`, and Volunteer roles (`role`), as
  `/volunteer/<slug>`.
- A fifth content type, Charity pages (`charity-page`), addressed as `/{path}`. Hatamoto only lets a
  page have child pages when it has a kit content type, so Donate and Get involved use it: it gives
  `/donate/thanks`, `/donate/manage` and `/get-involved/apply`. The review screen therefore lists five
  content types.
- Three forms: Volunteer application (8 fields), Contact (4 fields) and Newsletter. Volunteer
  application and Contact keep their answers for 365 days. Newsletter answers are stored so
  `subscriber-sync` can read them. No form stores an IP address.
- 17 pages: Home (a story hero, causes, impact figures, appeals and a call to volunteer), Donate,
  Thank you and Manage my gift (the donation pages, filled by `donations`), Ways to give, Get involved,
  Apply to volunteer (with its form), About, Governance, FAQ, Contact (with its form), Newsletter (with
  its form), Privacy, Accessibility, Fundraise for us, Give in memory and Corporate support. The plain
  pages hold placeholder text you replace.
- Header menu: Causes, Campaigns, Impact, Volunteer, About, Donate. Footer menu: Ways to give, Manage
  my monthly gift, Fundraise for us, Governance, FAQ, Contact, Newsletter, Privacy, Accessibility. A
  location that already holds a menu is kept: add the items by hand.
- The five plugins and the `omotenashi` theme, from the registry.

Not included: sample causes, campaigns, reports or roles, photos, plugin settings and legal text. Add
your own in the editor.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `omotenashi` the active theme (a fresh site does this by itself).
- `popups` declares `site.scripts`. That is your own tick (see Permissions).
- Comments stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all five plugins. Every permission the review screen marks "Handle with care"
stays a separate tick.

- `site.scripts`: `popups` needs it to show the appeal bar. Without the tick there is no appeal bar and
  nothing else breaks.
- `donations` has no such permission. It sends visitors to checkout.stripe.com and billing.stripe.com.

On the command line this is `--grant popups:site.scripts`.

## After applying

1. Add your Stripe secret or restricted key in the Donations settings. Use test keys first.
2. In Stripe, add the webhook `https://<your site>/p/donations/stripe/webhook` with these 8 events:
   `checkout.session.completed`, `checkout.session.async_payment_succeeded`,
   `checkout.session.async_payment_failed`, `invoice.paid`, `invoice.payment_failed`,
   `customer.subscription.updated`, `customer.subscription.deleted` and `charge.refunded`. Paste its
   signing secret (`whsec_`) into the Donations settings.
3. Turn on the wallets and the Bacs, SEPA or ACH debit methods you want in the Stripe dashboard.
4. Turn on the Stripe customer portal, with cancelling and updating a card allowed, so donors can
   manage a monthly gift.
5. Set the currency, the preset amounts and the outcome lines ("25 buys ...") in the Donations
   settings.
6. Enter your registered charity number and nonprofit status.
7. Set the receipt sender and the statement text.
8. In the UK, turn Gift Aid on and check the declaration wording against HMRC guidance.
9. Choose the mail service under Settings > Email. Receipts need it.
10. Add photos for your causes, campaigns and home page.
11. Write the Governance, Privacy (donor data and retention) and Accessibility texts.
12. Set the `form-alerts` recipient for volunteer applications.
13. Set the `subscriber-sync` provider for the Newsletter form.
14. Add your first cause and your first campaign in the editor (Content > Causes and Campaigns).

## Data kept

Form answers (Volunteer application, Contact) stay in Hatamoto for 365 days and no IP address is
stored. Newsletter sign-ups have no retention period: subscribers are kept until you delete them
(set a retention in Forms if you want one). `donations` anonymises gifts after 7 years by default (you can choose 1 to 10 years) and keeps
Gift Aid declarations while they are in force plus 6 years. Background checks are recorded on a role as
"needed for this role" and are never collected online. `form-alerts`, `subscriber-sync`,
`share-buttons` and `popups` keep what their own READMEs list. If a number here differs from a plugin
README, the plugin README wins.

## Updating an existing site

Update the plugins and the theme first, then apply the kit again. Pages, forms, types and menus that
already exist are kept as they are: only the missing ones are added. That includes a form with the same
slug, such as a `contact` form your site already has. A second apply prints
`already applied: nothing to change`.

## Apply

```
hatamoto kit apply charity                                  # fresh site; add
                                                            # --grant popups:site.scripts for the appeal bar
hatamoto kit apply charity --activate-theme --homepage \
  --grant popups:site.scripts                               # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.
