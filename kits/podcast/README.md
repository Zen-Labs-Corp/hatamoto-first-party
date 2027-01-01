# podcast kit

An independent podcast on your own site: episode pages with a player, show notes and a transcript,
a page for every guest, a podcast feed that every app can read, and listener support with a private
feed for supporters. It installs three plugins and the `kazahana` theme, adds two content types,
12 pages, two forms and two menus. It needs Hatamoto with SDK 0.32 or newer (`content.access` and
`kit.forms`: linked entries, audio uploads, feed import); an older core refuses the kit. Plugin details:
[members](../../plugins/members/README.md#podcast-feed),
[payment-links](../../plugins/payment-links/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Plugins: `members` (`>=0.3.0 <1.0.0`; sign-in, supporter plans, newsletter, the podcast feed and
  private supporter feeds), `payment-links` (`^0.1`; one-off tips) and `share-buttons` (`^0.1`).
- Theme: `kazahana` (`^1.3`), made active.
- Content type **Guests** (`guest`), addressed as `/guests/<slug>`, archive `/guests`: role and links;
  the name is the title, the photo is the featured image and the bio is the body.
- Content type **Episodes** (`episode`), addressed as `/episodes/<slug>`, archive `/episodes`: audio,
  duration, episode number, season, type (full, trailer, bonus), explicit, guests (pick them by ID
  until the editor offers a picker), transcript, and a Feed group with the episode ID from an old host
  (`guid`), audio size (`audio_bytes`) and audio type (`audio_type`). Episodes open in the post editor:
  the show notes are the body, the episode art is the featured image, and who can listen is set in the
  editor's **Who can read this** card (Public, Members, Paid subscribers or a plan). With the post
  editor, the episode's own fields (audio, duration, guests, transcript, feed fields) are under
  **More actions > Details**, and an episode needs audio set there before publishing.
- 12 pages: Home, Listen, Support (`/subscribe`), Sign in, Welcome, Account, About, Advertise,
  Be a guest, Contact, Privacy and Terms.
- Two forms: Be a guest and Sponsor enquiry.
- Menus: Header with 5 items, Footer with 11, including the podcast feed.

## What the owner ticks on the review screen

- `members`: `client.key`, which limits sign-in requests per visitor address and keeps keyed hashes only. Without it there is no per-visitor-address limit; the per-email limits still apply.
- Use **Home** as the homepage.
- Make `kazahana` the active theme (a fresh site does this by itself).
- Comments on episodes, with sign-in by email. You moderate from Comments. The apply refuses
  comments on a site that has no public address yet.

## Permissions

`grant: "all"` covers all three plugins. None of them asks for a permission the review screen marks
"Handle with care", and no plugin script runs on your public pages.

- `members`: db, kv, settings, mail.send, entities.read, terms.read, media.read, http.fetch,
  builder.data, log. `media.read` reads each audio file's size and type for the feed.
- `payment-links`: settings, http.fetch, db, mail.send, log.
- `share-buttons`: settings.

## After applying

1. Open the **Podcast** tab of `members` and fill in the show: title, description, author, owner
   name and e-mail (the e-mail is public in the feed), category, language and artwork.
2. Set up Stripe for `members`: a restricted key, a webhook endpoint
   `https://<your site>/p/members/hooks/stripe` and its signing secret, all in the `members`
   settings; see [Stripe setup](../../plugins/members/README.md#stripe-setup). Use test mode first,
   run a test payment, then switch to the live keys.
3. Set the mail identity: the site's mail settings in Settings > Email, and in the `members`
   settings the **Sender name**, **Sender email** and **Postal address**.
4. Check **Be a guest** and **Sponsor enquiry** in Forms: who is notified and how long submissions
   are kept.
5. Write the Privacy and Terms pages before you publish.
6. Paste your app links into the Listen page once the show is listed in each app. The feed address
   is `/p/members/podcast.xml` on your site.
7. Publish one episode, run the check on the Podcast tab, then submit `/p/members/podcast.xml` to
   Apple Podcasts, Spotify and the other directories.
8. Set up `payment-links` for the tips: a restricted key with read access to Events and Checkout
   Sessions (and Payment Links read), your links in its Settings tab, and a Stripe webhook
   `https://<your site>/p/payment-links/webhook` for `checkout.session.completed` and
   `checkout.session.async_payment_succeeded`; see the
   [payment-links README](../../plugins/payment-links/README.md).
9. Support: create a Payment Link in your Stripe account and add it in the `payment-links` Settings
   tab. The page editor has no field for the tip buttons' URL yet, so put the link in the Support
   text above the buttons. The buttons stay inactive until `payment-links` offers an editor field.

## Moving in

Bring a show from another host in Settings > Import > Import from another platform, kind feed. Choose the
`episode` type and map the feed fields: `guid`, the enclosure
(`audio`, `audio_bytes`, `audio_type`), duration, season, episode, episode type, explicit and the feed description (show notes) to `content`.
The `hatamoto import feed` command imports into posts only, so use the wizard for episodes.
Keeping the audio at its old address is the default; copying it into the library obeys the audio
limit below.

At the old host, set `itunes:new-feed-url` to the new feed address and redirect the old feed
address to it with a 301. Keep `podcast:locked` on in the show settings so no other host can claim the show.

## Uploads

Audio and video uploads are limited by `MEDIA_MAX_AV_MB` (default 300 MB, a host setting). Limits
you set in Settings > Media stay under it. A reverse proxy in front of Hatamoto needs a request body
limit above it too: for nginx that is `client_max_body_size`, see the reverse proxy guide in the
Hatamoto documentation.

## Music licences

You need the rights to every piece of music and every clip in an episode. Feeds and directories
distribute the file worldwide. Keep your licences. Podsafe and royalty-free music still has terms.

## Data kept

- `members` keeps members, the feed cache, private-feed tokens and fetch counts (counts for 90
  days); see [Data kept](../../plugins/members/README.md#data-kept).
- Form submissions are kept for 365 days, without an IP address.
- `payment-links` keeps what its README lists.
- `share-buttons` keeps nothing.

## Updating an existing site

Update `members` to 0.3.0 or newer first, then apply the kit. The apply ensures each item by key: a
site that applied the publisher kit keeps its own `episode` type (5 fields, at `/podcast`). The feed
works with it. To get the new fields, add them by hand in the type editor (`guid`, `audio_bytes`,
`audio_type`, `episode_type`, `explicit`, `guests`) and add the `guest` type. Menus the site already holds are kept, so add Guests, Listen and the podcast
feed link to them by hand; the publisher's episode archive stays at `/podcast`.

On a site that already had pages, the kit adds Listen, Support, Episodes and the other new pages without menu links and leaves your Home page as it is. Add the links in Settings > Menus and choose the homepage in Settings > General when you want them.

A site that applied the kit's 0.1.0 keeps its `episode` type: in the type editor add a text field `content` (title Show notes) and set **Editor** to Post editor to get show notes, the featured image and the access card. Add the field before you import, so the
feed description lands in it. Episodes saved under 0.1.0 have no show notes, and adding the field does not backfill them: enter the notes by hand or import again. Pages you already have keep their text on a 0.1.0 site, including old bracketed placeholders such as `[Host name]`; replace them by hand.

## Apply

```
hatamoto kit apply podcast --accept-comment-warnings      # fresh site
hatamoto kit apply podcast --accept-comment-warnings --activate-theme --homepage    # existing site
```

Comments on episodes go on only with `--accept-comment-warnings` and a site address. Without the
flag the kit applies and says `comments left off`. Add `--dry-run` to print the steps and change
nothing.
