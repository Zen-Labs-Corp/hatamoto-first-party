# publisher kit

An independent publishing business in one kit: a newsletter, a magazine or a research desk that
lives on your own site, with members, paid subscriptions and email in one place, and the archive
and the audience kept on your own domain. It installs eight plugins and the `kazahana` theme,
adds an Episodes content type, 14 pages and two menus. It needs Hatamoto v1.5.1 or newer, the
first release that carries `content.access` (`sdk ^0.31`); an older core refuses the kit. Plugin details:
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
  - **Home**: the homepage. It is the `kazahana` front page (issue line, lead story, category
    rows) with the `members` sign-up section, which the theme places after the category rows as
    the sign-up band once there are posts.
  - **Subscribe**, **Sign in**, **Welcome** and **Account**: one per path the `members` plugin
    serves (`/subscribe`, `/signin`, `/welcome`, `/account`). Each holds the section the plugin
    fills, with a short intro above it.
  - **Support us**: a text and the `payment-links` button.
  - Start here, About, Authors, Recommendations and Contact, with short starter text you edit;
    Privacy, Terms and Email policy say what to write, and you replace them before you publish.
- Header menu: Latest, Archive, Podcast, About, Subscribe. Footer menu: About, Start here, Authors,
  Podcast, Recommendations, Support us, Account, RSS, Privacy, Terms, Contact. Archive is the post
  archive (`/blog`) and RSS is the site feed (`/feed.xml`); change those two items if you move
  them. A location that already holds a menu is kept: add the items by hand.
- The eight plugins (`members` 0.1.3 or newer in the 0.1 line) and the `kazahana` theme (1.2.2 or newer in the
  1.x line), from the registry.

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

- With the tick, `popups` can show a bar on your public pages. The kit adds no campaign: you add
  the bar in the Settings tab of `popups`, for example one that links to `/subscribe`.
- Without it, no bar shows. Nothing else breaks: the plans on `/subscribe` and the sign-in
  form on `/signin` always show, and the `members` sign-up section on Home still shows, in the
  theme's sign-up band position.

`members` adds no script to your public pages.

## After applying

Nothing is charged until your Stripe keys are in (step 1), and newsletters need an email provider
key (step 4). Sign-up, confirmation and sign-in mail go out through the site's own mail as soon as
site mail works (step 3).

1. Open Settings > Plugins > Members. Paste your Stripe keys (test mode first).
2. Create your tiers and prices there.
3. Pick the mail sender under Settings > Mail.
4. Add your email provider key and set the domain records it asks for (SPF and DKIM, per provider).
5. Fill in the sender name and address, and a postal address for the email footer.
6. Write the welcome email.
7. Replace the starter text on Privacy, Terms and Email policy with your own, and add your email
   address or a contact form to Contact.
8. Import your subscribers and your posts when you move from another publishing platform.
9. Point your domain at the site.
10. Ask the old platform to stop its subscription fee and its billing.
11. Tick `site.scripts` for `popups` if you want a bar, then add it in the `popups` Settings tab
    (see Permissions).
12. Support us: create a payment link at your Stripe account and add it in the `payment-links`
    plugin. The page editor has no field for the button's URL yet (see the
    [payment-links README](../../plugins/payment-links/README.md)), so put the payment link in
    the text block above the button. The button stays inactive until `payment-links` offers an
    editor field.
13. In the `kazahana` theme settings, turn on the members links (`members_links`). Set the header
    button in the site settings (Header button) and point it to `/subscribe`; the theme's red
    button and bands follow it.

A paid post that is emailed to free readers carries the text up to the cut and a link to subscribe.
Editors see Members and Emails only; everything else is for the owner.

## Data kept

All of it by `members`, in the plugin's own database, each field for one reason:

- Members and their email address, plan and list choices: active members are kept. Unsubscribed
  or lapsed members are deleted after `retention_months` without activity (default 24), and
  pending members after 30 days. Reader data is never sold.
- Sign-in links: valid for 15 minutes.
- Sessions: 30 days.
- Send logs: 13 months.
- Card data: only at Stripe. The site never receives, stores or logs it.

Two other plugins keep data in their own tables:

- `payment-links` keeps one row per confirmed payment (customer email, amount, currency) for 24
  months by default (1 to 120 in its settings).
- `polls` keeps one row per counted answer and the tallies, with no names, email addresses or IP
  addresses, until the form is removed from its setting.

If a number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins and the kazahana theme first, then apply the kit again. Pages and menus that already exist are kept as
they are: new pages are created, and new menu items go in by hand.
A site that applied 0.1.0 keeps its Home page as it is: to match the 0.1.1 front page, delete the
Welcome text from Home in the page editor and keep the members sign-up section.

## Apply

```
hatamoto kit apply publisher --accept-comment-warnings      # fresh site
hatamoto kit apply publisher --accept-comment-warnings --activate-theme --homepage    # existing site
hmctl site create <slug> --domain news.example.com --kit publisher
```

Comments, and the community policy of the Episodes type, go on only with
`--accept-comment-warnings` and a site address. Add the flag to every `hatamoto kit apply` that
should turn them on, on a fresh site too; without it the kit applies and says `comments left off`.
Add `--dry-run` to
print the steps and change nothing.
