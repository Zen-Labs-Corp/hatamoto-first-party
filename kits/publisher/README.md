# publisher kit

An independent publishing business in one kit: a newsletter, a magazine or a research desk that
lives on your own site, with members, paid subscriptions and email in one place, and the archive
and the audience kept on your own domain. It installs eight plugins and the `kazahana` theme,
adds an Episodes content type, 14 pages and two menus. It needs a Hatamoto release that carries
`content.access`, v1.4.x or newer (`sdk ^0.31`). Plugin details:
[members](../../plugins/members/README.md),
[share-buttons](../../plugins/share-buttons/README.md),
[popups](../../plugins/popups/README.md),
[payment-links](../../plugins/payment-links/README.md),
[auto-translate](../../plugins/auto-translate/README.md),
[alt-text](../../plugins/alt-text/README.md),
[stock-photos](../../plugins/stock-photos/README.md),
[polls](../../plugins/polls/README.md).

## What it creates

- Content type **Episodes** (`episode`), addressed as `/podcast/<slug>`, with its archive at
  `/podcast`.
- 14 pages:
  - **Home**: a welcome text and the members sign-up section.
  - **Subscribe**, **Sign in**, **Welcome** and **Account**: one per path the `members` plugin
    serves (`/subscribe`, `/signin`, `/welcome`, `/account`). Each holds the section the plugin
    fills.
  - **Support us**: a text and the `payment-links` button.
  - Start here, About, Authors, Recommendations, Contact, Privacy, Terms and Email policy, with
    placeholder text you replace.
- Header menu: Latest, Archive, Podcast, About, Subscribe. Footer menu: About, Start here, Authors,
  Podcast, Recommendations, Support us, Account, RSS, Privacy, Terms, Contact. Archive is the post
  archive (`/blog`) and RSS is the site feed (`/feed.xml`); change those two items if you move
  them. A location that already holds a menu is kept: add the items by hand.
- The eight plugins and the `kazahana` theme (1.2 or newer in that line), from the registry.

Not included: sample posts, episodes, prices, tiers or legal texts. Tiers and prices are set in
the `members` plugin, never in a page.

## What the owner ticks on the review screen

- Use **Home** as the homepage.
- Make `kazahana` the active theme (a fresh site does this by itself).
- Comments on posts, with sign-in by email. The review screen shows two comment warnings. The
  apply refuses comments on a site that has no public address yet.

## Permissions

`grant: "all"` covers all eight plugins. Every permission the review screen marks "Handle with
care" stays a separate tick.

`popups` declares `site.scripts`. That is your own tick: nothing in the kit grants it.

- With the tick, the sign-up bar of `popups` shows on your public pages.
- Without it, no bar shows. Nothing else breaks: the sign-up band on the `kazahana` home page and
  the members sign-up section always show.

`members` adds no script to your public pages.

## After applying

Nothing is charged and no email is sent until you finish steps 1 and 4.

1. Open Settings > Plugins > Members. Paste your Stripe keys (test mode first).
2. Create your tiers and prices there.
3. Pick the mail sender under Settings > Mail.
4. Add your email provider key and set the domain records it asks for (SPF and DKIM, per provider).
5. Fill in the sender name and address, and a postal address for the email footer.
6. Write the welcome email.
7. Replace the Privacy, Terms and Email policy placeholders with your own text.
8. Import your subscribers and your posts when you move from another publishing platform.
9. Point your domain at the site.
10. Ask the old platform to stop its subscription fee and its billing.
11. Tick `site.scripts` for `popups` if you want its sign-up bar (see Permissions).
12. Support us: create a payment link at your Stripe account, add it in the `payment-links`
    plugin, and set the URL of the button. The page editor has no field for it yet: see the
    [payment-links README](../../plugins/payment-links/README.md). Until then the button shows
    its label only.
13. In the `kazahana` theme settings, turn on the members links and point the header button to
    `/subscribe`.

A paid post that is emailed to free readers carries the text up to the cut and a link to subscribe.
Editors see Members and Emails only; everything else is for the owner.

## Data kept

All of it by `members`, in the plugin's own database, each field for one reason:

- Members and their email address, plan and list choices: kept until 24 months after the last
  activity, then deleted. Reader data is never sold.
- Sign-in links: valid for 15 minutes.
- Sessions: 30 days.
- Send logs: 13 months.
- Card data: only at Stripe. The site never receives, stores or logs it.

If a number here differs from the members README, the plugin README wins.

## Updating an existing site

Update the plugins first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply publisher                                # fresh site
hatamoto kit apply publisher --activate-theme --homepage    # existing site
hmctl site create <slug> --domain news.example.com --kit publisher
```

On an existing site, add `--accept-comment-warnings` to switch comments on. Add `--dry-run` to
print the steps and change nothing.
