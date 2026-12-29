# publisher kit

An independent publishing business in one kit: a newsletter, a magazine or a research desk that
lives on your own site, with members, paid subscriptions and email in one place, and the archive
and the audience kept on your own domain. It installs eight plugins and the `kazahana` theme,
adds an Episodes content type, 14 pages and three menus. It needs Hatamoto v1.5.8 or newer, the
first release where a kit sets theme settings (`kit.theme-settings`, with `content.access` and `sdk ^0.31`); an older core refuses the kit. Plugin details:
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
  - **Home**: the homepage. It is the `kazahana` front page (lead story, Most read, latest posts,
    a side column with the about card, Start here, the latest episode and the authors) with the
    `members` sign-up section, which the theme places after the post list once there are posts.
  - **Subscribe**, **Sign in**, **Welcome** and **Account**: one per path the `members` plugin
    serves (`/subscribe`, `/signin`, `/welcome`, `/account`). Each holds the section the plugin
    fills, with a short intro above it.
  - Every page except Home opens with its title as the page heading.
  - **Authors** lists every author with a public profile (up to 24, by name); it stays empty until
    an author's Public profile is on.
  - **Support us**: a tip text and the `payment-links` button "Send a tip".
  - Start here (ways into the publication: front page, archive, podcast, about, authors), About
    (how we work, what it costs), Authors, Recommendations (tools, reading, listening) and
    Contact, with short starter text you edit;
    Privacy, Terms and Email policy say what to write, and you replace them before you publish.
- Header menu: Latest, Archive, Podcast, About. The theme draws its own Sign in link and Subscribe
  button (to `/subscribe`).
  Start here menu (the theme's `start` location): Where to begin, About this publication, Who
  writes it, Every post, by month, The podcast. The theme shows it in the front page's side column.
  Replace these items with links to your own best posts (step 17). Footer menu: About, Start here, Authors,
  Podcast, Recommendations, Support us, RSS, Privacy, Terms, Contact; the theme adds Sign in and Account. Archive is the post
  archive (`/blog`) and RSS is the site feed (`/feed.xml`); change those two items if you move
  them. A location that already holds a menu is kept: add the items by hand.
- The `kazahana` theme setting "Sign in and account links" (`members_links`) is turned on (a value
  you already set is kept).
- The eight plugins (`members` 0.1.9 or newer in the 0.1 line) and the `kazahana` theme (1.3.0 or
  newer in the 1.x line), from the registry.

Not included: sample posts, episodes, prices, tiers or legal texts. Tiers and prices are set in
the `members` plugin, never in a page. Sample content for a demo site comes with the publisher
site type, not with the kit.

## What the owner ticks on the review screen

- `members`: `client.key`, which limits sign-in requests per visitor address and keeps keyed hashes only. Without it there is no per-visitor-address limit; the per-email limits still apply.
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
  form on `/signin` always show, and the `members` sign-up section on Home still shows, after the
  post list.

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
13. Site settings: set the site name (the nameplate) and the tagline (shown in the theme's issue
    line and on the about card). Under Themes > Colours and fonts, set the primary (brand) colour
    to `#b3283a` (the theme's camellia) or to your own. The setup wizard saves a colour of its
    own, which replaces the theme's.
14. `kazahana` theme settings: the kit turns on "Sign in and account links" (`members_links`): Sign
    in, Account and Save for later show, and the Subscribe button goes to `/subscribe`. If it is
    off (you set it before applying), turn it on. A Header button set in the site settings takes
    precedence; leave it empty or point it to `/subscribe`.
15. `kazahana` theme settings: turn off "Drop cap on posts" (`drop_cap`) for the plain post
    opening of the default look. Leave "About card on the home page" (`show_intro`) on.
16. `kazahana` theme settings, "Most read on the front page" (`most_read`): "views" (default)
    shows the posts read most in the last 30 days; while the site has few readers, choose
    "Start here" (`start_here`) once step 17 is done, or "off".
17. Menus: edit the Start here menu and point its items at your best posts and episodes (the
    theme shows up to five in the side column, four in the Most read strip).

Comments are on (see Apply). There is no likes feature yet; the theme shows no likes row.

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
For 0.1.2, update `members` to 0.1.9 and `kazahana` to 1.3.0 first (the apply refuses older
installed versions). Applying again then adds the Start here menu and nothing else. To match,
remove the Subscribe item from the header menu, and copy the new page texts in by hand if you
want them.
For 0.1.3, update Hatamoto to v1.5.8 first. Applying again turns on `members_links` unless you
already set it. Existing pages and menus are kept, so by hand: remove the footer Account item (the
theme adds Sign in and Account), add a hero section with the page title at the top of each page
except Home, add the entry list block (content type slug `person`) to Authors, and remove the duplicate
headline on Contact, Privacy, Terms and Email policy.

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
