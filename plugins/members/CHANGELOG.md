# Changelog

## Unreleased

- Private podcast audio: an episode whose audio is a private library file (a private folder or a private attachment, no public address) is signed in the private feed with `media.sign` after the member's plan holds (original size, 24 hours, one call for up to 500 files); the public feed leaves such an enclosure out. The feed's `ETag` then changes every 12 hours, so a 304 never approves a link with less than 12 hours left, and a poll holding the current `ETag` gets its 304 without the feed being built or a link minted; the stored feed never holds a link. The entry's `audio` field may be a media id, a bare file name, a site path or an address on the site's own host; an address on another host is never matched to a private file. The feed check warns about a public episode whose audio is private. If one file cannot be signed (deleted or no longer private) only its enclosure is dropped; if the host cannot sign at all (grant missing, no link secret) every private enclosure is dropped and public files keep their address. The feed never fails for it.
- New permission `media.private`, known to core 1.5.11; the owner approves it on update. Core 1.5.11 signs private-folder files once the grant is held; private attachments need core 1.5.12. The release is planned as 0.5.1; the SDK range is unchanged.

## 0.5.0

- New permission `client.key` (the owner approves it on update). The plugin counts sign-in, sign-up and course enrolment requests per visitor address and hour from the key the host gives each request, new setting **Sign-in requests per visitor address and hour** (`signin_per_address_hour`, default 30, 0 turns it off). Past the limit the page answers as always and sends no mail, so it says nothing about any account. The network of the visitor (the /64 of an IPv6 address, from the host's network key) is counted too, at four times that limit, so changing address inside a network does not get round it. A host that gives no key (or no address) leaves the per-address limit off; the 5 per email address limit and the site-wide limit are unchanged. Needs core 1.5.11 or later with the declared SDK range; nothing else changes there.
- Sign-up origin check: `POST /signup` from another site is refused (403), like sign-in; the README already said so.
- Sign-in origin check: hosts are compared as punycode, so a site address stored in Unicode (`bücher.example`) accepts the `xn--` form a browser sends. The plugin cannot read a site's other host names, so the site address stays the one that is accepted.
- Account export: the plan part now includes the billing company.
- Certificates: a course order that is refunded or withdrawn marks the certificate of that course as withdrawn (migration 020); if the student buys the course again or is enrolled by hand, the certificate is valid again under its old code. The check page answers 410 "Certificate no longer valid" and shows no name; the certificate leaves the student's account page.
- Retention: a certificate no longer keeps its student for ever. It is kept for `order_retention_years` (default 10) from the day it was issued; after that the member is deleted with it by the hourly clean-up, like any inactive member.
- Mail quota: a sign-in, confirmation, receipt or certificate mail refused by the host with `rate_limited` is queued, unless a delivery or renewal run already retries it itself (migration 021, table `mail_retry`) and sent again by the new one-minute job `mailretry`, five per run. The queued text is sealed with `data.seal`, so a waiting sign-in link is not readable in a database dump; a host without sealing queues nothing. Link mails expire after 10 minutes, receipts and certificates after 24 hours; at most 500 wait, oldest first (a mail put back keeps its place). A mail that fails for another reason is tried three times in all, then dropped. The README Limits section documents the host quota (360 an hour, burst 10).
- Access picker: the choice for the course of a lesson is now labelled "Students of this lesson's course (lessons only)". On a page or post it grants nobody (fail closed); the README says so.
- Site address: when it is empty the Members page shows a warning, and sign-in, sign-up, enrolment, checkout and billing answer "This site is not ready" with a 503 that names the missing address instead of a bare retry text.
- Courses tab: a course with no open offer says "No open offer: nobody can join yet". A course without an offer stays closed by design; the README explains how to open a free course.
- Migrations 020 and 021. The `mailretry` cron and `on_cron_mailretry` timeout are new in the manifest.

## 0.4.5

- Sign-in: `POST /signin` from another site is refused (403), the same check checkout already had. Only the host of the `Origin` is compared, so an http or https mismatch, a default port or letter case does not lock out a real sign-in, and `null` passes. Course enrolment uses the same check. A request without an `Origin` header, such as a plain client, works as before.
- Data export: `/p/members/export/me` now includes a `plan` object (tier, status, interval, collection, period end, cancel at period end, past due since, complimentary tier and end).
- Regression fixtures for full Stripe-shaped events (checkout, subscription updated and deleted, invoice paid and failed) so the mapper stays lenient with every field Stripe sends.
- The update needs no new permission and no migration.

## 0.4.4

- Feed-only mode: the new setting **Member sign-in and accounts** (`sign_in_enabled`, default on, so existing sites are unchanged). Off: `/subscribe`, `/signin`, `/welcome` and `/account` redirect to the home page, the sign-in, signup, account, checkout, portal, course enrolment, session and private-feed routes answer 404, and the plugin sets no cookie. The public podcast feed keeps working. The Members, Tiers and Emails tabs say that sign-in is off.
- Podcast feeds: **Item author from field** (`author_field`) on the Podcast tab writes each item's `itunes:author` from an entry field. Changing it rebuilds the stored items in the background; the feed keeps serving the old ones until then.
- Migration 019 adds `podcast_show.author_field`.
- No new permission. The update lists four pages the plugin may redirect (`/subscribe`, `/signin`, `/welcome`, `/account`); they redirect only while sign-in is off.

## 0.4.3

- A signed-out visitor who presses **Choose people and join** on `/subscribe` now signs up with an email the site has never seen: the sign-in page says "Create your account", sends the confirm mail, and the link in it opens the people form of that plan.
- With **Offer the free plan** off, that household join still works. Only the join link of a plan you offer for a household does; any other `/signin?join=1` still signs in known members only.
- The update needs no migration and no new permission.

## 0.4.2

- Podcast feeds: a repeat request for an unchanged feed is answered from memory, for the public feed and each private feed.
- Podcast feeds: an entry taken offline without the editor (command line) leaves the feeds at the next feed request, without waiting for the hourly check. The sweep for unpublished episodes covers the 20 newest drafts; older ones leave at the hourly check.
- Podcast feeds: with no site address set, no feed items are built and the feeds answer 503; the Podcast tab says to set the site address. Items are rebuilt once after the update.
- Sign-in and sign-up say that sign-in is not ready while the site has no address, instead of a page that waits for a mail that cannot be sent.
- Structured data of an entry that is not public no longer lists its audio file (associatedMedia).
- An episode audio address must be a path on the site or an http(s) address; other values are left out of the feed. The transcript link in the feed is always a full address ending in #transcript.
- A Stripe checkout and the checkout return ignore a tier that does not exist or is a course tier. A subscription event with such a tier still applies its status change (cancel, delete, past due) to the member who holds that subscription; only the tier is not granted.
- The update needs no migration and no new permission.

## 0.4.1

- Podcast feeds: an entry published without the editor (command line, seed content, an import) now reaches the public and private feeds at the next feed request, without a re-save. A feed request checks the newest entries at most once every 10 seconds; an import starts a full walk of the show's type.
- The update needs no migration and no new permission.

## 0.4.0

- People on a membership: one payer holds a membership for several people who have no sign-in of their own. Each person has a name, a date of birth, an age group, tier eligibility, registration answers and consents. `/account` shows **Who is on it?** for a household tier, and `/subscribe` links a household tier to it (`/account?join=<tier>`).
- Tier pricing per person or per family: a tier can charge a price for each person (Checkout quantity is the people on the membership, kept in step with the live subscription when someone is added or removed) or one price for the household with a limit on adults. A tier can limit the age of each person.
- Age is counted on a cut-off date and grouped into named age groups; both are settings. New settings: age cut-off, age groups, who may open sensitive details, how long people are kept, and a code of conduct version and link.
- Registration questions in **Directory fields** can be asked once per membership or for each person, filled in by the office only, or sensitive. They never appear in a listing.
- Built-in details: date of birth, emergency contact, medical notes, photo, parental and code-of-conduct consents. Medical notes, the emergency contact and sensitive answers are sealed with `data.seal` and opened only by the roles you allow; every opening is logged.
- Members > People for owners and editors: a list with age group, tier, payer, payment and what is missing, filters with counts, a people CSV, and a printable trip sheet. Sealed details in the trip sheet and the CSV are for the roles you allow, and each is logged.
- People are deleted a number of seasons after the membership ends (`people_retention_seasons`); the log of openings after 24 months. A member's data export includes their own people, with sealed details opened for them. Deleting a member removes their people.
- `access.visitor` with `shares_identity`: other plugins that read the visitor get the signed-in payer's level, tiers, a subject (`m<number>`) and verified address. Never a person on the membership.
- Migration 018 adds people, person_answers, consents_people, seal_opens and four tier columns. Nothing earlier changes.
- New permission `data.seal`: existing installs re-grant it (sealed details stay unavailable until then).

## 0.3.1

- A tier can have a renewal date (a day from 1 to 28 and a month). New yearly subscriptions are anchored to it at 00:00 UTC; joining within 14 days before it is free until the date, and joining on it starts the normal yearly cycle.
- New setting **First payment on tiers with a renewal date** (`first_payment`): Part (default) pro-rates the first payment, Full charges the full yearly price now.
- Monthly instalments can end at the renewal date: the subscription is set to end then, from the signed Checkout webhook.
- Invoice plans on a tier with a renewal date are anchored to it.
- `/subscribe` shows the next renewal date, and the number of instalments when they end at the renewal date.
- Migration 017 adds three tier columns. Nothing earlier changes.
- No new permission.

## 0.3.0

- Public podcast feed at `/p/members/podcast.xml`: the published, public entries of the content type you name, rebuilt on publish, update and delete and every hour.
- Members > Podcast for owners and editors (editors read, owners save): show settings, the feed address and a feed check for what a directory would refuse.
- New permission `media.read`: size and type of library audio for the feed, and artwork size for the check. Existing installs re-grant it; until then the feed uses the entry's own size and type fields.
- A private feed for each paid or complimentary member at `/p/members/podcast/<token>.xml`: public, members, paid and the member's tier episodes, `itunes:block` on, and one "Your support has ended" item once the plan lapses. A revoked, unknown or malformed link answers 404.
- `/account` shows the feed with links for Apple Podcasts, Overcast and Pocket Casts, a field to copy and **Make a new link**; the old link stops at once. The member's export lists the link's dates and fetch days, never the link.
- Members > Podcast > Private feeds for owners: live links, the ones fetched by more than 6 apps in 7 days, and Revoke.
- The Emails tab lists episodes next to posts, and the issue of an entry with audio opens with its episode line and a Listen button.
- The hourly clean-up deletes fetch counters and revoked links after 90 days.
- Migration 015 adds `podcast_show`, `podcast_items` and `podcast_feed`. Migration 016 adds `podcast_tokens` and `podcast_fetches`. Nothing earlier changes.
- No new permission for the private feed.
- The dashboard reads its post and source lists from `/admin/insights` views (internal).

## 0.2.0

- Billing every 3 months: a tier can have a quarterly price next to the monthly and annual ones; `/subscribe` shows the interval toggle for the intervals on sale, and `/account`, the Members tab and the dashboard revenue count the plan.
- Delivery or pickup per tier: the buyer chooses before Checkout, Stripe collects the delivery address (countries limited per tier) and the plugin stores it from the signed webhook only.
- A statement the buyer ticks before paying, set per tier.
- Perks per tier: a perks text and an optional code shown on `/account` for members of that tier only.
- Members > Deliveries for owners and editors: runs per tier, a member list with states, a packing list CSV, mark sent or collected, "on its way" and "ready to collect" mails sent once per member, close and reopen a run. Runs are deleted 24 months after their date.
- Tiers paid by invoice cannot include delivery, pickup or a statement.
- No new permission. Migration 014 adds columns and tables; nothing earlier changes.

## 0.1.13

- Member directory: opt-in listings with consent, office approval of a first listing, public search at `/directory`, members-only fields, sitemap rows. Off by default.
- Pay dues by Stripe invoice (card or bank transfer), annual-only tiers, a free sign-up switch, an hourly renewal reminder and an owner-only Renewals view with CSV.
- Files behind sign-in: a media item set to Members, Paid subscribers or a tier opens only for visitors who may read a post at that level; the 403 page shows the members gate. Needs Hatamoto v1.5.5; the plan picker on the gate also needs v1.5.5.
- The manifest now declares `sdk` `>=0.32.0 <0.34.0`. Now installs on Hatamoto v1.5.4 (SDK 0.32); v1.5.1 to v1.5.3 are not supported by this version.
- The plan picker on the gate runs under the host's 250 ms filter default: when the plugin is slow it may be skipped and the gate fails open to the plain gate.
- A file set to "Students of this lesson's course" is not supported; use "Students of <course>".
- No new permission, no new migration beyond 012 (directory) and 013 (dues).

## 0.1.12

- A course enrolment with an empty student name is stored as an empty string.
- Erasing a member also blanks unlinked orders that hold their address, and the member's export includes their orders.
- Newsletter consent is respected on course enrolment.
- The hourly clean-up prunes unpaid course orders.
- No new permission, no migration.

## 0.1.11

- A free enrolment now ends on a card with a button to start the first lesson.
- A student who is on no list no longer gets a list welcome email.
- On a site with courses and no plans, the plan block on /account is hidden for a free member. Sites that sell plans, or have courses off, keep it.
- The certificate names the site as issuer, not the host name.
- The `members_course_enrol` section documents its enrolled variant.
- No new permission, no migration.

## 0.1.10

- Certificates: a student who has ticked every published lesson of a course gets one certificate, issued once, with a code in the form `XXXX-XXXX`. The student is sent to the certificate page and gets an email with the check link. Anyone can check a code at `/p/members/verify?c=XXXX-XXXX`; an unknown code answers 404. The name on a certificate is set on /account and is kept as it was issued. No new routes were added: the check page and the name form use the existing verify and preferences routes.
- Members > Courses has an Overview view (owner only, `/admin/courses?view=overview`) with enrolments, revenue after refunds, the share who finished and where students stop, over 30 days for one course. The course list shows the price and the students' progress, and warns about a published lesson that is open to everyone and not a free preview.
- Members export and CSV: the member's own download now includes enrolments, progress, orders and certificates. The Members CSV has two new columns at the end, `courses` and `courses_finished`.
- Deleting a member from the Members tab now removes their course data. Their orders stay with amounts and dates, and the buyer's address and name are removed from them.
- Retention change for existing sites: the hourly clean-up no longer deletes a member who has a live enrolment, an order paid inside the new setting **Keep course orders for (years)** (`order_retention_years`, default 10, at most 12) or a certificate. Course orders older than that setting are now deleted, which earlier versions never did. The default of 10 years applies as soon as the plugin is updated, so open Settings and change it if your tax rules ask for a different period.
- Course pages: the JSON-LD for a course adds the price (`offers`) and the length (`hasCourseInstance`).
- Adds a database migration (course certificates, and the address and name are removed from orders of members deleted before this version that are over 30 days old; an order still open keeps them). No new permission.

## 0.1.9

- Free enrolment: a course with a price of 0 can be joined on /enrol, with an email address and an optional newsletter tick. A new address is signed in at once; an existing address gets a sign-in link by email.
- Course and bundle sales through Stripe Checkout: promo codes, and Stripe Tax when you switch it on. Course pages show a price card, the lesson gate offers Enrol now, and the course catalogue shows prices. Until the keys are saved and the offer is synced, buyers see "Enrolment opens soon".
- Receipts by email for every order. The owner can refund a whole order, and a refund made in Stripe ends the access too. A partial refund keeps access.
- EU withdrawal: a buyer who did not tick the waiver can withdraw from /account within 14 days and gets the whole price back.
- Members > Courses has Offers (prices, bundles, sync with Stripe, Check key) and Orders (with a Refund button), for the owner only.
- Stripe: the restricted key now also needs Refunds (write). Add the webhook events `charge.refunded` and `checkout.session.expired`. Check key names a scope the key lacks.
- Adds a database migration (course offers and orders). No new permission.

## 0.1.8

- Course and lesson pages show the course outline: the lessons by module, free previews and locked lessons marked, and ticks for the lessons a student has finished. Lessons follow their publication order (manual ordering follows once the core provides it).
- Lesson pages for enrolled students: Mark complete, the previous and next lesson and the position in the course. It works without JavaScript.
- /account: My courses with progress and a Continue link (not shown to members without a course; themes that ship their own account section do not show it).
- The courses builder source lists the published courses (title, link, cover, level, length and lessons; the price stays blank until paid courses ship).
- The outline is added to pages under `/courses/` only: a course or lesson with a custom URL pattern or a locale prefix gets no outline.
- Adds a database migration (course progress). No new permission.

## 0.1.7

- Courses: with the setting Courses on Auto (the default), course features switch on once the site has a published course. On or Off overrides it. A site without courses works as before.
- A lesson without the free preview tick is readable only by members enrolled in its course. Others see the teaser and a gate that names the course, its lessons and free previews, with a sign-in link.
- "Who can read this" offers "Students of this lesson's course" and one "Students of <course>" choice per course while courses are on. A lesson is locked by choosing it (automatic locking from the preview tick comes in a later release).
- Members > Courses (owner and editor): the courses with their lessons, open or closed, and Students: search, enrol a member by hand, revoke.
- Course pages under /courses/ are no longer kept in the page cache.
- Adds a database migration (course map and enrolments, and new event kinds and a consent source, reserved for the course features). No new permission.

## 0.1.6

- Newsletter sends through Postmark are much faster: the post is stored once per issue as a Postmark template and each message carries only the reader's own links, so a list of 20,000 takes about 30 minutes on a quiet site for a typical number of links (a post with very many links sends slower). The templates are deleted when the issue is done. If Postmark refuses the template, the issue is sent as before.
- The send gives way to readers: when the site is busy it does less that minute or waits for the next one, and the plugin may run one more instance (5, up to 160 MiB of memory instead of 128 MiB at worst); the send backs off when it had to wait for a slot.
- A message whose outcome is unknown (the server stopped during a Postmark call) is looked up at Postmark: if Postmark has it, it counts as sent; if Postmark has no trace of it on two looks ten minutes apart, it is sent again. One that cannot be checked stays "unconfirmed", and so does one older than 30 days.
- Adds a database migration (two columns on sends).

## 0.1.5

- Answers the new `access.gate` request: on a members-only post the core asks the plugin for the plans on offer (name, monthly and yearly price, trial, benefits), who the reader is (signed in, free or which plan they hold) and where the sign-up and checkout forms post. A theme can use it to show a plan picker in the gate; without one the gate looks as before. The question is read-only and never calls Stripe. The anonymous checkout form must also send the buyer's `email`.
- Until Stripe is set up the gate stays plain, as /subscribe shows no checkout either.
- Requires Hatamoto v1.5.5 or later (SDK 0.33).

## 0.1.4

- /subscribe: the email field comes first, then Monthly or Yearly, then the plans, under "Choose a plan". A plan with a free trial says what it costs after the trial, and visitors who already subscribe get a Sign in link.
- /signin: after asking for a link, the page shows the address it went to (remembered for 15 minutes, never put in the link) and what to do if nothing arrives. Signed in, it shows your address. The card no longer repeats the page's "Sign in" title.
- /welcome: shows your address, "You're in. <Plan> starts today." after a payment, and a short description under each email list. With a post to go back to, the button saves and takes you back to it.
- /account: your address, the plan with its price and renewal date, a short summary under each saved post, and the list descriptions.
- Email lists have an optional description (up to 300 characters), set in Members > Emails.
- The sign-up form's email field shows "Your email".

## 0.1.3

- Newsletter sends through Postmark go out in smaller requests, so a large list (20,000 readers) sends completely instead of stopping the plugin.
- Site mail: when the site's mail server cannot be reached, the email is tried again later (up to five times) instead of being marked unknown.
- Retention: members who unsubscribed by the email link, or whose paid plan ended, and who are on no email list are deleted after the retention period, like unsubscribed members. A reader who keeps using the site while signed in is kept.
- Newsletter: a post too big to go as one Postmark message is refused when you plan or test-send it, instead of failing for every reader.
- Forms: email fields offer autofill; the monthly/annual choice and the plans on /subscribe are grouped for screen readers.
- Admin: the Members, Emails and Import tabs' selects and fields have labels for screen readers.
- Site mail adds the one-click List-Unsubscribe headers to newsletter issues (and test sends, not the welcome email) on a host that accepts them; an older host still gets the mail without them.
- New `GET /p/members/session` for a theme's header: signed in or not, name and saved count (see Use).

## 0.1.2

- Join free now signs up a new reader: the address gets a confirm link and becomes a free member with a consent record. Plain sign-in still never reveals whether an address is a member.
- Email lists: a default "Newsletter" list on new and upgraded sites, new members join default lists, and the owner creates, renames and deletes lists in Members > Emails.
- Emails: the post picker lists posts only; the test address is filled in.
- Import: the Stripe line reflects a live key check, and a refused key stops instead of retrying.
- Tiers form labels are tied to their fields; unsubscribe pages use the plugin's page style.

## 0.1.1

- Shorter directory description.

## 0.1.0

First release.
