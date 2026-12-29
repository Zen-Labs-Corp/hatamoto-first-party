# members

Members, paid subscriptions and newsletters: email sign-in, free and paid tiers through Stripe, posts sent as email, member import and a growth dashboard.

This version covers free and paid members: visitors sign up with their email address and a recorded consent, sign in with a single-use link (no password), keep a small account with saved posts and email preferences, and download their own data. The owner can add paid tiers, billed monthly or yearly through Stripe, and restrict posts to paying subscribers. The site team gets a Members tab with search, labels, a manual add, complimentary plans and a CSV export, and the owner a Tiers tab. It also sends a post as an email to the readers you choose (see Newsletter), imports members from a CSV file with a dry run first (see Import members), and shows a growth dashboard (see Dashboard).

**Requires Hatamoto v1.5.4 or later (SDK 0.32); v1.5.5 adds files behind sign-in and the plan picker.** Hosts v1.5.1 to v1.5.3 are not supported by this version. v1.5.5 is the first core that asks the plugin for the gate's plan data (`access.gate`, SDK 0.33) and keeps files behind sign-in (`access.check` for media). The manifest admits SDK 0.32 and 0.33 (`>=0.32.0 <0.34.0`); on v1.5.4 the plugin installs but shows the plain gate and the core has no members-only files. The plan picker on the gate runs under the host's 250 ms filter default, so it may be skipped when the plugin is slow, and the gate then fails open to the plain gate.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Make sure the site can send mail and that its site address is set (Settings, General, Site address), so the links in the mails are absolute. While it is empty the Members page shows a warning at the top, and sign-in, sign-up, course enrolment, checkout and billing answer "This site is not ready" with a 503 that names the missing address.
3. Open the plugin's **Settings** tab and fill in the sender name, the postal address and, if you like, a welcome text.
4. Put the signup form where you want it: add a **members_signup** section to a page.

The plugin owns four page paths:

- `/subscribe`: the plans. Under "Choose a plan" it shows the email field (for a visitor who is not signed in), the Monthly / Yearly choice and the plans: the free sign-in and one card per paid tier with a monthly and a yearly price (a **members_pricing** section; a page without one gets it added). When the first plan has a free trial and a yearly price, a line says what it costs after the trial, and a visitor who is not signed in gets an "Already a subscriber? Sign in" link.
- `/signin`: the sign-in form, the "check your email" notice and the Continue button of the emailed link. The notice names the address the link went to and what to do if nothing arrives; signed in, the page shows the member's address. The address is kept for 15 minutes (see Data kept) and is never put in a link. Plain sign-in never reveals whether an address is a member. **Join free** on `/subscribe` opens `/signin?join=1`: there a new reader gets the double opt-in mail, and its link makes them a free member with a consent record. **Choose people and join** on a household tier opens `/signin?join=1&from=/account?join=<tier>` for a signed-out visitor: a new address gets the same confirm mail, and its link opens the people form.
- `/welcome`: where a member lands after signing in, with their address, the welcome text and their email lists, each with its description. After a payment the heading reads "You're in. <Plan> starts today." and the page says a receipt was sent to the address; that depends on receipt emails being turned on in your Stripe account. With a post to go back to, the button reads "Save and keep reading" and returns there.
- `/account`: the member's address, plan with its price and renewal date, email lists with their descriptions, saved posts with a short summary taken from each post's excerpt (never its body), a link to download their data, and Sign out.

Create these pages with a section of the matching type (`members_pricing`, `members_signin`, `members_welcome`, `members_account`), or add a text block with the anchor `members` and the plugin fills it. A theme can put a Save button on a post with the `plugin/members/save` partial, called with a value that holds the post's `id` and `path`, or with a plain form that posts `entity_id` and `return_to` to `/p/members/save`.

`GET /p/members/session` tells a theme's header who is signed in. It answers `{"signed_in":false}` for a visitor without an active session, and `{"signed_in":true,"name":"...","saved":3,"account_url":"/account","signout_url":"/account"}` for a member. `name` is empty when the member gave none, and `saved` is the number of saved posts. Sign-out is a form on `/account` (it needs the page's token), so `signout_url` points there. The answer is `Cache-Control: private, no-store` and never holds the address. Any other answer (an error, a 404 on a site without the plugin) means signed out.

The pages work without JavaScript.

### Members-only posts

The plugin is the site's access provider. In the post editor, **Who can read this** offers Public, Members, Paid subscribers and one choice per tier. Archived tiers stay listed as "<name> (archived)" so a post that already uses one keeps its label. The choices come from the `access_options` source and list at most 48 entries, active tiers first.

On a members-only post the core also asks for the gate's plan data (`access.gate`): a Free plan, then the tiers the /subscribe page offers (at most 7), with prices, trial and benefits, whether the reader is signed in and which plan they hold, and the checkout and sign-up form targets. A theme draws its plan picker from it. The question only reads the database. Until Stripe is set up, or if the plugin fails, the core shows the plain gate.

- **Members**: any visitor with a confirmed, active sign-in.
- **Paid subscribers**: a member with a paid plan or a complimentary plan.
- **A tier**: a member whose plan or complimentary plan is that tier.

Everyone else sees the teaser (the part before the cut) and, below it, the gate card. The card is the `members_gate` section: "This post is for members" with a Join free link, or "This post is for paying subscribers" with a See plans link, and a sign-in link. It carries no tier names and nothing about the visitor, because it sits in the shared cached page. A theme that defines its own `members_gate` section replaces it. A lesson locked with **Students of this lesson's course** requires the tier slug `enrolled`. For that case the gate data holds one plan, whose id starts with `course-`, named after the course, with the lesson and preview counts as features and the price (or "Enrolment opens soon") as the summary. A theme author who draws the gate from the plan data should treat this plan as a course to join and not as a tier to buy, and send the visitor to the form targets given with it. The page of a signed-in visitor is not stored in the shared page cache. Access is decided from the plan the plugin keeps, never by a call to Stripe while a page loads, and any doubt or error shows the teaser, never the full post.

The teaser page is cached for up to 60 seconds, so a reader who pays while a post is open may need to reload it once to see the full text.

### Members-only files

A file set to Members, Paid subscribers or a tier in the media library follows the same rules as a post. A visitor without access gets a 403 page with the `members_gate` card ("This file is for members", a Sign in link, and Join free or See plans). The plugin decides from the plan it keeps, never from Stripe, and any doubt denies. A file set to "Students of this lesson's course" is not supported; use "Students of <course>" instead. The response is `private, no-store` (set by the core). A download link that redirects to the file (for example a download counter) counts the click even when the file is then refused.

### Courses

When the site has a published `course` entry, the plugin switches its course features on (the **Courses** setting, below). A course holds `lesson` entries as its children, served at `/courses/<course>/<lesson>`. A lesson is locked by choosing **Students of this lesson's course** in **Who can read this** (or **Students of <course>** on any page): only a member enrolled in that course reads it, and a free preview lesson stays open to everyone. Others see the teaser and a gate that names the course with its number of lessons and free previews, and a sign-in link. A lesson that is not locked is open, so lock every lesson that is not a preview. After updating a site that already has courses, open Members once so the plugin learns about them.

In **Members > Courses** (owner and editor) the owner sees each course with its lessons, can close or open it, and under **Students** can search, enrol an existing member by email with an optional end date, and revoke an enrolment. A site without courses sees no change and no Courses tab.

**After turning courses on.** The first time, check these in order:

1. Open Members once, so the plugin learns about the courses.
2. In **Who can read this**, choose **Students of this lesson's course** on every lesson that is not a free preview. The Courses tab shows a warning on a course that has a published lesson which is open to everyone and not marked as a preview.
3. In **Offers**, make a price for each course you sell and sync it. Save the Stripe key and webhook first (see Stripe setup).
4. Open `/enrol` and run a test order with a free course or a Stripe test key.

**Video is locked by page, not by file.** The gate decides who sees a lesson page. A video file or an embed address that sits on the page is not protected: anyone who has the file's address can open it. Host lesson video where the host itself restricts access (a private or signed link) when the file must not leak.

**The `/courses/` prefix is not cached.** While courses are on, pages under `/courses/` are not kept in the shared page cache, so a student's ticks and a locked lesson are never served to someone else.

**Selling courses.** In **Members > Courses > Offers** (owner only) the owner makes an offer for one course or for a bundle of courses, with a price and a currency, and syncs it with Stripe. A course with the price 0 is free. Until the Stripe keys are saved and a paid offer is synced, buyers see "Enrolment opens soon". Visitors enrol on `/enrol`: free courses with an email address, paid ones through Stripe Checkout, which accepts promo codes and, when the setting is on, collects tax with Stripe Tax. A buyer who is signed in, or whose address is new, is signed in at once. An address that already belongs to a member gets a link by email, and the course is added when the link is opened. The newsletter is joined only when the buyer ticks the box, and only once the address is confirmed by a sign-in link from an email; until then the wish is kept as an unconfirmed consent. The buyer can tick a box to start at once and give up the 14-day right of withdrawal; without it the buyer can withdraw from `/account` for 14 days after paying and gets the whole price back. A full refund, from the owner under **Orders** or in Stripe, and a withdrawal end the access the order gave; a partial refund keeps it.

Course and lesson pages show the course outline to every visitor: the lessons grouped by module, in the order they were published, with free previews and locked lessons marked. A student (a member with an active enrolment) also sees ticks on the finished lessons and, on a lesson page, the position in the course, previous and next links and a **Mark complete** button (a plain form, no JavaScript needed; doing it twice changes nothing). On `/account` a student sees **My courses** with progress and a **Continue** link to the first unfinished lesson. A theme that ships its own `members_account` section does not show My courses. Course pages are matched under `/courses/` only: a course or lesson with a custom URL pattern or a locale prefix gets no outline. A lesson gated to Members shows as locked only to visitors who are not signed in; other gates (paid, tiers) show locked to anyone not enrolled. The outline is built from up to 400 published lessons on the site; past that the pages stay as they were. Lessons follow their publication order until the core provides a manual order. The `courses` builder source lists the published courses for a catalogue page; its price stays blank until paid courses ship.

**Students of this lesson's course** (shown in the picker as "(lessons only)") means the course a lesson belongs to. The picker is the core's and offers it on every entry, but only a lesson has a course to check: on a page or post the choice grants nobody, enrolled students included, so the page stays locked (the check fails closed and nothing leaks). Use **Students of <course>** to lock a page or post to one course.

**A course needs an offer.** A course with no open offer cannot be joined, free or paid: the enrol page says "This course is not open for enrolment". This is by design, so a course is never joinable by accident. Make a free offer (price 0) in Members > Courses > Offers to open a free course; the Courses list shows "No open offer: nobody can join yet" under the price until you do.

**Certificates.** A student who has ticked every published lesson of a course gets one certificate for that course, issued once even if the button is pressed twice. The student is sent to the certificate page, and gets an email with the check link. The certificate shows the student's name, the course title, the number of lessons and minutes and the date, as they were when it was issued: a renamed course or an edited lesson does not change it. Each certificate has a code of eight letters and digits, written `XXXX-XXXX`. Anyone can check it at `/p/members/verify?c=XXXX-XXXX` (capitals, small letters and the dash are optional). An unknown code, or a certificate that was deleted, answers "not found" with a 404 status. A certificate whose course order was refunded by the owner or withdrawn by the buyer is marked withdrawn at that moment: its check page answers 410 with "Certificate no longer valid" and shows no name, and it is gone from the student's account page. The row stays until the retention below ends. A student who buys the course again after a refund, or whom the owner enrols again by hand, gets the same certificate back under its old code: the withdrawn mark is cleared when the enrolment comes back. The page needs no script; print it or save it as a PDF from the browser. There is no separate certificate route: the check page is the `c` form of the existing verify route. A student sets the name on `/account` (the form posts to the existing preferences route); a certificate issued without a name takes the first name the member sets, and after that it does not change.

**Overview and lesson check** (Members > Courses). The owner has an **Overview** view (`/admin/courses?view=overview`, owner only because it shows revenue) for one course at a time over the last 30 days: the students who enrolled, the revenue per currency after refunds, the share of students who finished, and where active students stop, by the furthest lesson they ticked. The Courses list also shows, per course, the price, the progress of the students and a warning for a course with a published lesson that is open to everyone and not a free preview.

## Directory

A member directory for an association or a club: members on a current plan list themselves, and visitors search and browse the listings. It is off until you turn on **Member directory** in Settings. While it is off nothing is listed and the `/directory` page is left as it is.

**Who may list.** A member on a current plan: a trial, an active plan, a past-due plan still inside its days of grace, a canceled plan until the end of the paid period, or a complimentary plan. A free sign-up cannot list. A member lists from `/welcome` (right after joining) or from **Directory listing** on `/account`, by giving a listing name, filling in the fields you chose and ticking the consent box. The consent wording and its version are recorded. A member can edit the listing or withdraw it at any time from `/account`; withdrawing deletes the listing and its details and keeps only the consent record, stamped with the withdrawal date.

**Approval.** With **Approve first listings** on (the default) a member's first listing waits as pending. In **Members > Directory** the office sees the waiting listings, approves or declines them, and can hide or show a listed one. An approved member gets an email. Edits to a listing that is already listed go live at once and are not reviewed again. With approval off the first listing goes live at once.

**What visitors see.** Create a page at `/directory` with a section of the type `members_directory` (and, for the profile, `members_profile`; a page without a profile section gets one added). Search and browsing work as plain links and a plain form, without JavaScript:

- `/directory?q=oak&f1=merchant&letter=H&page=2`: `q` searches the listing name and the public field values, `f1` and `f2` filter on the first two public fields marked **Filter**, `type` filters by tier, `letter` by first letter, `page` pages through the results.
- `/directory?member=<slug>`: one profile.

A profile that is not listed, whatever the reason (withdrawn, hidden, declined, still pending, unknown, erased, or its member no longer on a current plan), shows the same "Not a current member" view with the normal 200 status. The page does not say which of these it was.

**Fields.** The details a listing can carry are the **Directory fields** setting in Settings: at most 16, each with a key, a label, a kind (text, long text, url, email, phone, select or multi select), options for the selects, who sees it, and whether it is a filter. **Members > Directory > Fields** (owner) shows the list as the plugin reads it, with any problems, and a suggested set to copy into Settings. Details marked for members only are shown only to a signed-in member on a current plan, never to a visitor, a free sign-up or a lapsed member, and the search does not read them. An email address or phone number is never shown to a visitor who is not signed in. Long text is edited in a single-line box, up to 2,000 characters.

**Lapse.** The directory checks the member's plan each time it is read: when a plan ends, the listing disappears from the next request, and when the plan comes back the listing returns as it was. The office's own hide is kept separately from this.

**Who can see it.** **Who can see the directory** is Public (anyone) or Members (only members on a current plan; everyone else sees a sign-in prompt and no listings).

**Search engines.** In Public mode the sitemap lists `/directory` and one address per listed profile (`/directory?member=<slug>`, at most 4,999). In Members mode the sitemap lists none of them; hide the `/directory` page from the sitemap as well, in the page's own settings. Profiles carry no structured data (JSON-LD) in this version, and a search engine may treat a profile address as the `/directory` page.

## People on a membership

One payer can hold a membership for several people who have no sign-in of their own: a household, a class, a group. The membership, its plan and its Stripe subscription belong to the payer; the people are rows on it.

- **Tiers.** In the Tiers tab a tier is priced for **One person** (as before), **Each person** (the Checkout quantity is the number of people on the membership) or **Family** (one price, with a limit on adults). A tier can also limit the age of each person. Checkout counts the people from the database, never from the form, and is refused when a person is outside the age limits or there are more adults than the family tier allows. One membership has one tier.
- **Joining.** `/subscribe` links a household tier to `/account?join=<tier>`; the payer signs in (a new address creates the account there), adds the people (name, date of birth, emergency contact, medical notes, photo and parental consents, the code of conduct when you ask for it, and your registration questions) and then pays. Adding or removing a person on a live per-person plan updates the Stripe quantity with proration. At most 12 people per membership.
- **Age.** Age is counted in full years on the cut-off date (**Age cut-off month** and **day**, default 1 September) so it stays the same all season. An age group is the first group in **Age groups** that holds the age.
- **Registration questions.** Entries of **Directory fields** can be asked once per membership (`payer`) or for each person (`each_person`); such a question never appears in a listing or on a public page. **Office only** questions are not asked of members; the office fills them in. **Sensitive** answers are sealed.
- **Sealed details.** The emergency contact, medical notes and sensitive answers are sealed with `data.seal` and stored unreadable. **Who may open sensitive details** (`sensitive_roles`) lists the roles that can open them: the owner always, and the editor if you choose. A role outside the list gets "not allowed" before anything is read. Every opening, trip sheet and CSV with sealed columns writes a log row (who, which person, which detail, when) in the same step that reads it; the log holds no names and is deleted after 24 months.
- **Members > People** (owner and editor). A list of people with age group, tier, payer, whether the payer is paid up and what is missing (a medical note on file, no emergency contact, no date of birth, a code of conduct to accept again), filters with counts (each age group, unpaid, no photo consent), **Open medical** and **Open emergency** for the roles allowed to, a **Trip sheet** (a print page of emergency contacts and medical notes for a group or tier, opened from an address you copy) and the people CSV. No person's name is shown on any public page.
- **Code of conduct.** **Code of conduct version** `conduct_version` (0 asks for nothing) and **Code of conduct link** `conduct_url`. Raising the version asks everyone to accept again.
- **Retention.** People, their answers and consents are deleted **Keep people for (seasons)** (`people_retention_seasons`, 1 to 7, default 2) years after the membership ended (no live plan or comp). While a membership has people, the inactive-member clean-up does not delete the member.
- **Other plugins.** The plugin answers `access.visitor` and shares identity: a signed-in payer gets the level, tiers, a subject (`m` and the member number) and the verified sign-in address. Never a person on the membership.

## Paid subscriptions

The owner manages tiers in the **Tiers** tab (owner only): a name, a slug that cannot change after it is created, benefits (one per line), a currency, a monthly, an every-3-months and an annual price (any of them; at least one), trial days, and an optional founding seat cap. A tier can also carry delivery settings (**Includes delivery** with the countries it ships to, **Pickup allowed** with a pickup text), a **perks text** and an optional **perks code**, and a **statement** the buyer must tick. Saving a tier creates or updates its Stripe product and prices; a price is never changed in place, so a new amount gets a new Stripe price and existing subscribers keep the one they bought. A tier that did not finish syncing shows "not synced" with a Sync button. Archiving a tier hides it from new buyers; its members keep what they have.

- A visitor picks a tier and an interval on `/subscribe` and continues to Stripe Checkout, which Stripe hosts. Card details never reach the site.
- Back from Checkout, a buyer who was signed in, or whose address was new, is signed in on the `/welcome` page with a one-time link tied to that Checkout session. If the address typed at Checkout already belongs to a member (a reader who joined free and upgrades while signed out), nobody is signed in, confirmed or changed at that point: the payment is kept as a pending claim, away from the member's record, and the page says to check the email. The mail holds a claim link. Opening it (it works once, for 15 minutes) signs that member in and gives them the subscription, unless the account already holds a live one: then the claim stays pending and the page says nothing was changed. Later Stripe events for the subscription keep updating the pending claim. Any other sign-in by mail link (the member proved the mailbox again) also attaches the member's newest pending claim, under the same rule. A claim whose subscription is still live is never deleted: it stays, the prune job logs one fixed line, and the owner's Tiers tab lists it (masked address, tier, status, date, Stripe customer id) so it can be refunded or canceled in Stripe. A claim whose subscription has ended is deleted after 30 days. The plan itself comes from Stripe's signed events.
- A member created by a Checkout for an address the site had not seen is signed in and confirmed on the payer's word alone. The first sign-in by mail link ends every other session of that member, but until then whoever paid with the address has access to that account.
- **Billing every month, every 3 months or every year.** `/subscribe` offers the intervals some offered tier sells; a tier without the chosen interval is shown, and charged, at its own interval. Stripe holds an every-3-months price as a monthly price repeating every 3 months.
- **Delivery or pickup.** On a tier that includes delivery, the buyer picks delivery or pickup (when the tier allows both) before Stripe Checkout. For delivery Stripe Checkout collects the name and address, limited to the tier's countries; the plugin receives it only from Stripe's signed webhook, never from the `/subscribe` form. A tier that is paid by invoice cannot include delivery, pickup or a statement.
- **Statement before payment.** A tier with a statement shows it with a tick on `/subscribe`; the checkout is refused until it is ticked.
- **Renewal date.** A tier can renew on a fixed day of the year: set **Renews on** (a day from 1 to 28 and a month) in the Tiers tab; empty keeps renewing from the join date. A new yearly subscription is anchored to the next renewal date at 00:00 UTC. With **First payment on tiers with a renewal date** set to `prorate`, the member pays for the time left until the date; set to `full`, the full yearly price now and the date stays the same. Joining within 14 days before the date costs nothing now and the full price on the date; joining on the date itself starts the normal yearly cycle. `/subscribe` shows "Next renewal" on the card of a tier with a yearly price: the date the member is first charged. The anchor is fixed when the Checkout session is created and a session stays open for up to 24 hours, so a member who starts paying shortly before the anchor (the evening before the renewal date, or the evening before the billing day of monthly instalments) and finishes after it may be refused by Stripe or start an unanchored cycle; the member can then start again. A tier with a renewal date cannot have a free trial. Existing subscribers are not changed.
- **Monthly instalments to the renewal date.** On a tier with a renewal date and a monthly price, tick **Monthly instalments end at the renewal date**: a monthly subscription bills on the renewal day of the month (the first, shorter period is pro-rated) and is set to end at the renewal date, so the member pays the monthly price for each month up to it. `/subscribe` shows the number of payments.
- **Perks.** The perks text, and the perks code if the owner set one, show on `/account` for a member who holds that tier, and nowhere else (not on `/subscribe`, not in a gated page). The owner creates the code in Stripe as a promotion code; the plugin never creates codes.
- **Members > Deliveries** (owner and editor). A run is one dispatch to a tier: creating it copies the tier's members, with the address as it was then, into a list; **Refresh list** re-reads it while the run is open. Each member is *to send*, *to collect*, *sent*, *collected*, *hold* (payment failed) or *problem* (no address, or outside the delivery countries). The packing list is a CSV at the Members CSV address with `?view=deliveries&run=<id>`. **Mark sent** mails the member "on its way", and a pickup gets "ready to collect" (with the pickup text); each member is mailed once per kind however often it is clicked. **Mark collected** sends nothing. **Close run** makes the run read-only; **Reopen run** undoes it.
- Changing the plan, updating the card and cancelling happen only in Stripe's customer portal, reached from `/account` (Manage billing). The plugin has no cancel or change form of its own. A plan change there moves the member to the tier whose Stripe price the subscription now holds.
- A canceled subscription keeps access until the end of the period already paid. After a failed payment access continues for the setting **Days of access after a failed payment** (0 to 30, default 7), counted from the first failed payment, not from the period end. A successful payment ends it.
- The team can give a **complimentary plan** from the Members tab: a tier, an end date, or both. A tier without a date has no end; a date without a tier grants paid access but no tier. Dates are at most five years ahead.

### Invoices and renewals

A tier can be paid by invoice as well as by card. In the **Tiers** tab tick **Members may pay by invoice** on a tier that has an annual price; invoices are always for one year.

- **Setup in Stripe.** The restricted key needs **Customers** (write) and **Subscriptions** (write); a key without them makes every invoice join fail with a generic message on `/subscribe`. Turn on invoicing, enable bank transfer among the payment methods of invoices if you want it, turn on emailing finalized invoices, and choose what happens to invoices that stay unpaid. The plugin sends no payment settings: the account's invoice settings decide how an invoice can be paid. Add these events to the webhook endpoint: `invoice.finalized`, `invoice.overdue`, `invoice.marked_uncollectible` and `invoice.voided`. Without them a paid invoice and the subscription events still work, but a voided or uncollectible first invoice only ends access when the subscription is deleted.
- **Joining.** When a tier can be paid by invoice, `/subscribe` shows **Pay by card** and a **Send an invoice** section with the company, billing email, address, country and an optional VAT number; **Check the VAT number** appears only when Stripe rejects the number (a 400 answer), a key without permission gives the general invoice message. A signed-in member gets the invoice at once. A visitor who is signed out first gets a link by email (it works once, for 15 minutes); nothing is created at Stripe until the link is opened, so a mail scanner cannot start an invoice. The billing details go to Stripe only. While a signed-out request waits for its link it is held in the plugin's key-value store for at most 15 minutes and deleted when used.
- **Access.** The subscription starts active. With **Access before the first invoice is paid** on Until due (the default), access runs until the invoice's due date plus the days of grace; on None nothing is granted until it is paid. A later invoice that is open keeps access until its due date plus the grace, then the membership lapses even if Stripe has not moved the subscription yet. Paying gives access back at once. A voided or uncollectible first invoice grants nothing. A change of the setting applies from the member's next invoice event.
- **Reminders.** The hourly job mails a member once per period end, **Renewal reminder (days before the end)** days ahead. Invoice plans always get it; card plans only with **Remind members who pay by card**. Monthly and every-3-months plans get none. 0 turns reminders off.
- **Renewals tab** (owner only). Plans due in 30, 60 and 90 days, plans in grace, plans lapsed this year, the plans themselves (nearest end first, at most 200) and the invoices paid this year by tier and currency. The CSV is the Members CSV address with `?view=renewals`.
- **Renewal date.** An invoice plan on a tier with a renewal date is anchored to that date by the same rules as a card subscription, so it renews on that date.
- **Only paid members.** A site that sells paid membership only can turn **Offer the free plan** off.
- **Members-only files and the free plan.** While **Offer the free plan** is on, a file at the `members` level is open to any signed-in free member, including one whose paid plan has lapsed. To limit it to paying members, turn **Offer the free plan** off.

## Stripe setup

1. In the Stripe dashboard create a restricted key with write access to Products, Prices, Checkout Sessions, Refunds, the Customer portal, Customers (this covers customer tax IDs too) and Subscriptions. Customers and Subscriptions are needed only for payment by invoice; without them every invoice join fails. Course sales use Checkout in payment mode and refunds, so a site that sells courses needs Refunds (write). Paste it into **Stripe restricted key** in the plugin's settings. It is stored write-only and never shown again.
2. Add a webhook endpoint `https://<your site>/p/members/hooks/stripe` that sends exactly these events: `checkout.session.completed`, `customer.subscription.created`, `customer.subscription.updated`, `customer.subscription.deleted`, `invoice.paid`, `invoice.payment_failed`, `charge.refunded` and `checkout.session.expired`. Paste its signing secret into **Stripe webhook secret**.
3. Configure the customer portal in the Stripe dashboard (which changes and cancellations it allows).
4. Open the Tiers tab and press **Check key**. The tab shows whether the key is accepted and whether it is a test or a live key, read from the key prefix. Never the key itself. While courses are on, Check key also names a missing scope (Checkout Sessions or Refunds) without creating anything at Stripe.

Without a key, `/subscribe` still lists the plans, and checkout and billing say that payments are not set up. Events are accepted only with a valid signature, each event is applied once, and an event older than the last one applied is ignored.

## Settings

- **Sender name**: signs the sign-in and confirmation mails. It appears in the mail body.
- **Sender email**: shown in the mail footer as the contact address.
- **Reply-to address**: printed in the mail body as the address to write to.
- **Postal address**: printed in the footer of every mail the plugin sends.
- **Confirm new signups by email**: on by default. A new signup stays pending until the link in the confirmation mail is opened.
- **Delete inactive unsubscribed members after (months)**: 1 to 24, default 24.
- **Keep course orders for (years)** (`order_retention_years`): 1 to 12, default 10. Course orders are kept this long for tax records, counted from the payment date (or the creation date for an order never paid), then deleted. A certificate is kept for the same period from the day it was issued, and its student is deleted with it afterwards (see Data kept). Orders that were provably never paid (an expired Checkout, or an order that never reached Checkout) are deleted after 30 days; an order still open at Stripe keeps the normal retention, because it may have been paid. See Data kept.
- **Sign-in requests per visitor address and hour** (`signin_per_address_hour`): 0 to 1000, default 30; 0 turns it off. See Limits.
- **Welcome text**: shown on the page a member lands on after signing in, and used as the text of the welcome email.
- **Send a welcome email** and **Welcome email subject**: see Newsletter.
- **Stripe restricted key** and **Stripe webhook secret**: see Stripe setup. Both are write-only.
- **Days of access after a failed payment**: 0 to 30, default 7.
- **Offer the free plan** (`free_signup`): on by default. Off: no Free card on `/subscribe`, `/signin?join=1` only signs in known members (the household join from **Choose people and join** still creates an account), and the `members` level needs a paid plan.
- **Member sign-in and accounts** (`sign_in_enabled`, default on): off turns members into a feed-only plugin. `/subscribe`, `/signin`, `/welcome` and `/account` redirect to the home page, the sign-in, signup, account, checkout, portal, course enrolment, session and private-feed routes answer 404, and the plugin sets no cookie. The public podcast feed, webhooks and unsubscribe links keep working. See Feed only.
- **Days to pay an invoice** (`invoice_days_until_due`): 7 to 90, default 30. Read when the invoice is created.
- **Access before the first invoice is paid** (`invoice_first_access`): Until due (default) or None. A change applies to members at their next invoice event.
- **Renewal reminder (days before the end)** (`renewal_reminder_days`): 0 to 90, default 30; 0 is off. Yearly plans only, once per period.
- **Remind members who pay by card** (`renewal_reminder_card`): off by default; invoice members always get the reminder.
- **First payment on tiers with a renewal date** (`first_payment`): `prorate` (default) charges a late joiner for the time left until the renewal date; `full` charges the full yearly price now. Dates are at 00:00 UTC. See Paid subscriptions.
- **EU withdrawal waiver**: on by default. The course order form has an unticked box to start at once and give up the 14-day right of withdrawal; buyers who do not tick it can withdraw from their account. Off: no box and no withdrawal button.
- **Stripe Tax**: off by default. When on, Checkout collects tax with Stripe Tax, which must be set up in Stripe.
- **Courses**: Auto (default) turns course features on once the site has a published course. On or Off overrides it.
- **Member directory**, **Who can see the directory**, **Approve first listings**, **Directory introduction**, **Listing consent wording**, **Consent wording version**, **Directory fields** and **Listings per page** (`directory_*`): see Directory. Raising the consent wording version asks members again the next time they edit their listing; nobody is unlisted. Listings per page: 1 to 48, default 24.
- **Age cut-off month** and **day**, **Age groups**, **Who may open sensitive details**, **Keep people for (seasons)**, **Code of conduct version** and **Code of conduct link**: see People on a membership.
- **Newsletter provider** and the keys, regions and domains of each provider, **Count opens and clicks** (`track_opens`) and **Newsletter footer text**: see Newsletter. Keys are write-only and visible to the owner only; the Emails tab never shows them.

The From address of every mail is the site's own mail identity; a plugin cannot set it.

## Permissions

- `db`: stores members, tiers, consents, sign-in tokens, sessions, saved posts, events and processed Stripe events in the plugin's own tables.
- `kv`: keeps the address typed on the sign-in form for 15 minutes so the next page can show where the link went (keyed by a random value in the `sent` cookie), the address an editor last sent a test email to, and the Amazon SES signing certificate for a day. The request counters are in the database, not in kv, so a full kv store cannot switch the limits off.
- `settings`: reads its own settings.
- `mail.send`: sends the confirmation and sign-in mails, the welcome email, course receipts and the withdrawal and refund mails and, with site mail as the provider, newsletter issues.
- `entities.read`: finds the title of a saved post and the site address.
- `client.key`: gives the plugin a pseudonymous key of the visitor's network address for each request. The plugin uses it only to count sign-in, sign-up and course enrolment requests per address and hour (see Limits). It sees no address and no one can read an address from the key; the counter stores a keyed hash of it for one hour. A host that gives no key leaves the per-address limit off.
- `log`: writes a step name and an error code when something fails; never an address, token or cookie value.
- `terms.read`: resolves a tag segment of the newsletter to the posts that carry the tag.
- `http.fetch`: calls the Stripe API (`api.stripe.com` only) to sync tiers and course products and prices, start Checkout, create refunds, read a finished Checkout session and open the billing portal, reads customers and subscriptions (GET only, during the dry run of an import, to match paid members), and posts newsletter batches to the email provider you chose and fetches the signing certificate of Amazon SNS messages. It reaches only the hosts the manifest lists. It is never used on a page view or by the access check.
- `jsonld.enrich` (the hook that adds the course price and length to a course page's structured data) needs no permission of its own. It uses the `db` and `settings` permissions the plugin already holds.
- `media.read`: reads the size and type of an episode's audio file in the media library for the feed's enclosure, and the artwork's pixel size for the feed check. Without it the feed uses the entry's own size and type fields and the check lists episodes without a size.
- `media.private`: mints expiring links to an episode's audio file when that file is private (see Podcast private audio). Without the grant, or on a core older than v1.5.12, the private feed keeps its current behaviour.
- `data.seal`: seals the sensitive details of people on a membership (medical notes, emergency contact, sensitive answers) so they are stored unreadable, and opens them for the roles you allow. Existing installs are asked to grant it again.
- `builder.data`: answers the `access_options` source, which lists the choices of the post editor's "Who can read this" setting (see Use). It returns tier names and levels only, no member data.

## Data kept

With sign-in off (see Feed only) no member rows are created. Every row belongs to one member and is deleted with the member, except course orders, the request counters, suppressions, snapshots and import runs at the end of this list.

- **Members**: email address, name, note, status, how they arrived (the page they signed up on), when they joined, confirmed and were last active, and an optional complimentary tier and end date. For a paying member also the plan: tier, status, interval, the end of the current period, whether it ends then, the Stripe customer and subscription ids and the time of the last Stripe event applied. Members with no activity for `retention_months` months (default 24) are deleted when they are no longer readers. That covers members who unsubscribed as imported or lapsed, and members who are still active but unsubscribed by the link in an email or whose paid plan ended, when they are also on no email list. Activity is a sign-in by email link, or a signed-in visit to the site (a visit renews the session about once an hour); a reader who keeps using the site is kept. This holds unless they hold a plan, were paid up to a date inside that period, or have a complimentary plan that has no end or ended inside it. Unconfirmed (pending) members are deleted after 30 days. Neither rule deletes a member who holds a plan or has a signed-out purchase waiting to be claimed while its subscription is live. Neither rule deletes a member who has a live enrolment (not revoked, with no end date or an end date still ahead), an order paid inside the `order_retention_years` period, or a certificate issued inside that same period.
- **Consents**: the wording version, the page, how the consent was given (form, admin, import or checkout), whether it was confirmed and when. This is the proof of consent; it goes with the member.
- **Courses** (`course_map`): for each course entry its id, a short key, its slug and title, whether it is open, and its lesson and preview counts. Site content, not member data. Kept while the plugin is installed, also for a course that was unpublished, because enrolments point at it.
- **Enrolments** (`course_enrolments`): which member is enrolled in which course, how (by hand, free or by order), the start and end dates and when it was revoked. Deleted with the member.
- **Course progress** (`course_progress`): which lessons a member marked complete, for which course, and when. Deleted with the member.
- **Waiting mails** (`mail_retry`): a mail the host quota refused, with its address, subject and its text, sealed with the `data.seal` permission so a sign-in link is not stored as plain text, kept until it is sent or expires (10 minutes for a sign-in link, 24 hours for a receipt or certificate) and then deleted. Deleting a member does not remove a mail that waits for the address; it goes out or expires within 24 hours.
- **Course orders** (`course_orders`, `course_offers`): the offers the owner made, and for each order the Stripe session and payment ids, the amount, currency and tax, the status, the dates (paid, refunded, withdrawn, and when the buyer asked to start at once), the buyer's address and optional name and whether they ticked the newsletter. No card data. Orders are kept for `order_retention_years` years (default 10, at most 12) from the payment date, then deleted by the hourly clean-up. When the member is deleted, the order stays with its amounts and dates and the link to the member is cleared, and the buyer's address and name are removed from it, and from every order that holds the same address without a member link. An order that was provably never paid (an expired Checkout, or one that never reached Checkout) is deleted after 30 days; an open order that has a Checkout session is kept for the normal retention.
- **Certificates** (`course_certificates`): for each certificate its code, the member, the course, the name, course title, lesson and minute counts and the date as issued. Kept for the order retention (`order_retention_years`, default 10 years) counted from the day it was issued. After that the certificate no longer keeps its student: the hourly clean-up deletes the member with the certificate, as for any inactive member, so a student's name and address are not kept for ever. A certificate also goes when the member is deleted.
- **Directory listings** (`listings`): for a member who lists, the listing name, a web address slug, its state (pending, listed, hidden or declined), when it was approved and last changed, and the year the member joined. Deleted with the member.
- **Directory details** (`listing_values`): the value of each field the member filled in. Deleted when the member withdraws the listing, and with the member.
- **Directory consents** (`listing_consents`): the wording version, when it was given and when it was withdrawn. Withdrawing a listing keeps this row as proof of consent; it goes with the member. A listing and its consents follow the member: they stay as long as the member is kept and go when the member is deleted, including by the retention clean-up.
- **Delivery details** (`fulfilment` and `delivery_address` on the member, and the same two columns on a held payment claim): pickup or delivery and, for delivery, the name and address Stripe Checkout collected, received only from Stripe's signed webhook. Kept to send the member's deliveries while they are a member; deleted with the member (`retention_months`, at most 24 months after the plan ends) and at once by Delete. A held claim's copy moves to the member when the claim is used and goes with the claim otherwise.
- **Delivery runs** (`delivery_runs`, `delivery_items`): per run its tier, name and date, and per member the method, the state, a copy of the address and the dates it was sent or collected and mailed. Deleted with the member, and the whole run 24 months after its date.
- **People** (`people`): for each person on a membership the name, an optional date of birth, the tier, whether they are the payer, and their emergency contact and medical notes **sealed** (stored unreadable). Deleted with the member, and **Keep people for (seasons)** years after the membership ended (default 2), by the hourly clean-up.
- **People answers** (`person_answers`): the answer to each registration question, per person or per membership; a sensitive answer is sealed. Deleted with the person and with the member.
- **People consents** (`consents_people`): photo, parental and code-of-conduct consents of a person with the version, when and who gave them. Deleted with the person.
- **Sealed openings** (`seal_opens`): who opened a sealed detail, a trip sheet or a sealed CSV, for which person, which detail and when. No name or value. Not deleted with the member, and deleted after 24 months.
- **Tiers**: what the owner typed (name, slug, benefits, currency, prices, trial days, founding cap, order) and the Stripe product and price ids. Not member data. Kept; an archived tier stays so members and posts that use it keep their label.
- **Stripe events** (`stripe_events`): the id and type of each event the webhook applied, and a one-time claim (a hash of the Checkout session id) for each Checkout return, with the time. Used so an event or a return is applied once. Deleted after 90 days.
- **Sign-in tokens**: a hash only, never the token. They work once and for 15 min, and are deleted after that.
- **Pending claims** (`pending_claims`): a subscription paid at an anonymous Checkout with the address of an existing member, until that member opens the claim link: the hash of the Checkout session id, the member, the Stripe customer and subscription ids, tier, status, interval and period end. Moved to the member when the link is used, deleted after 30 days if not and its subscription has ended.
- **Invoice plans** (`invoices`, `renewal_reminders`, and on the member `collection`, `billing_company` and `invoice_due_at`): for each invoice of a plan paid by invoice its Stripe id, the plan it belongs to, the state, the amount, the currency and the dates; for each reminder the period end and the time it was sent; whether the plan is paid by card or invoice, the company name typed in the invoice form, and the due date that decides access. The billing email, the billing address and the VAT number go to Stripe only and are never stored here. A signed-out request for an invoice is held in the plugin's key-value store for at most 15 minutes, under a hash of the link's token, and deleted when the link is used. Deleted with the member; Stripe keeps its own records. Reminder rows are also deleted after 13 months.
- **Sessions**: a hash of the cookie value only, valid for 30 days and renewed while the member is active. Expired sessions are deleted hourly.
- **Email lists and labels**: which lists a member is on and which labels the team gave them.
- **Sign-in notice**: the address typed on the sign-in or sign-up form, in kv for 15 minutes, under a hash of a random value. It is not in the export and Delete does not remove it: it expires by itself.
- **Test address**: the last address each admin user sent a test email to, so the field is filled in next time. Kept 180 days, then forgotten.
- **Saved posts**: the id of each post a member saved.
- **Events**: sign-up, confirmation, sign-in, preference and export events with a short reference, for the member's own export. The sign-up event keeps the coarse arrival label (search, direct, social, newsletter, shared, import, added or other), never a URL.
- **Send logs**: one row per email sent to a member (which issue, the state, when it was opened or clicked). Deleted after 13 months, or with the member.
- **Welcome record**: one row per member who got the welcome email. Deleted with the member.
- **Webhook ids**: the ids of provider events already handled, so a repeat does nothing. Deleted after 30 days.
- **Suppressions**: a keyed hash of each address that bounced, complained or unsubscribed, never the address. Kept until the owner removes the row, so a refused address stays refused.
- **Request counters**: for the limits below, one row per address and hour (and one for the site-wide count of new-address mails), plus one row per 10-second window for the podcast feed check (no address). The row holds a keyed hash of the address that changes every hour, never the address, and a count. Rows of past hours are deleted by the hourly clean-up, so a row lives at most about two hours.
- **Snapshots**: one row per UTC day with counts only (members, paid, free, monthly recurring revenue and its currency, members who left, new paid members). No personal data. Deleted after 36 months.
- **Import runs**: for each import the file name, the preset, the column mapping, the counts and the state. No address. Deleted after 13 months.
- **Import staging** (`import_rows`): while an import is under way, the mapped fields of each row (address, name, note, tier hint, labels) and a keyed hash of the address. Deleted when the import ends, and in any case after 7 days. The uploaded file is never stored: the admin page reads it in your browser and sends only the mapped rows.
- **Podcast show** (`podcast_show`): one row of show settings, including the owner e-mail you type, which is public in the feed, and the progress of the hourly walk. Kept while the plugin is installed.
- **Podcast episodes** (`podcast_items`): one row per episode entry: its feed fragment, ID, access level, title, publish time and problems found. Deleted with the entry, or when it is unpublished or leaves the type.
- **Podcast feed** (`podcast_feed`): the built feed in parts, replaced on every build, no history. No listener data is kept for the public feed: the plugin does not log requests to it. The private feeds count fetches per link (see below).
- **Private feed links** (`podcast_tokens`): one per supporter: a random nonce, the SHA-256 of the link's token, when it was made, revoked and last fetched. The link itself is not stored as such: the account page works it out again from the nonce and the install key, which sits in the plugin's database. Kept while the member exists and deleted with them; a revoked link is deleted 90 days after it was revoked.
- **Private feed fetches** (`podcast_fetches`): per link, per UTC day, a count and a 12-character hash of the podcast app's name (the first word of its User-Agent). No address, no full User-Agent. It lets the owner see a link that many apps use. Rows older than 90 days are deleted by the hourly clean-up.
- **Cookies**: `s` is the session. `sent` (15 minutes, only on `/signin`) holds a random value, never the address. `ref` (30 days) holds one coarse arrival label such as search or social, never a URL; it is read at signup and kept on the signup event.

A member can download their profile, consents, lists and labels, saved posts, events, enrolments, course progress, directory listing, details and consents, the people on their membership with their answers and consents (the sealed details opened for them, and the opening logged), the delivery choice and address, delivery run rows (method, state, address copy and dates), the private feed (when the link was made, revoked and last fetched, and the fetches per day, never the link), invoices and renewal reminders (states, amounts and dates), orders (amounts and dates, no Stripe ids; this includes orders placed with the member's address before it was linked to the account, once the address has been confirmed by a sign-in link) and certificates (with the time one was withdrawn) from `/account`. The plan part holds the tier, status, interval, period end and the billing company given at checkout. The send logs and the welcome record are not in that file; the site team can give them on request. The owner can delete a member from the Members tab (Delete, then click again). That removes the member and every row above that belongs to them at once (consents, sessions, saved posts, events, directory listings, send logs and the welcome record), plus their people, answers and consents (the log of openings is kept, it holds no name), and any import staging rows that hold their address. A member whose subscription still bills cannot be deleted until the subscription is cancelled in Stripe. Entries on the suppression list are kept, as a keyed hash and never the address, so an address that unsubscribed or bounced is never mailed again. Data is never sold. Nothing leaves the site except what the Newsletter section lists, to the email provider the owner chose, and to Stripe, which receives the buyer's email address, the tier, the interval, the delivery or pickup choice, the tier's renewal date and the end date of monthly instalments (and the member number as a reference). No card data is ever sent to or stored by the site: it is entered on Stripe.

## Newsletter

A post can go out as an email. In the **Emails** tab (owner and editor) pick a post (the picker lists posts and the episodes of the podcast's content type, not pages), choose **Don't send**, **Send now** or **Send when published**, choose who gets it, send yourself a test (the test address is filled in with the one you used last) and press Save. A paid or tier post sends the full text to readers who may read it and the preview with a subscribe link to everyone else. Who may read it is decided as the site decides it for a visitor: an active or trialing subscription, a past-due one within the grace days, a canceled one until the end of its period, or a current complimentary plan (for a tier post, one of the post's tiers). The **Paid** segment is the same set.

An issue needs a **postal address** in Settings before the first send; without it the tab says "Send blocked: set a postal address in Settings first." and Save is off. One issue goes out per post.

### Providers

Choose one under **Newsletter provider**. Keys are write-only settings that only the owner can read or change; an editor can plan and test but never sees a key.

- **Site mail** (default): the site's own mail identity and its hourly quota (the Permissions tab shows it, default 360). The newsletter and the welcome email use at most half of it, so the other half stays for sign-in and confirmation links. On a host that accepts mail headers, newsletter issues (and test sends) carry the List-Unsubscribe headers too; the welcome email and an older host have the unsubscribe link in the body only. Use it for small lists within the quota.
- **Postmark**: server token, message stream (default `broadcast`), batches of up to 500. The best choice for large lists.
- **Amazon SES**: access key id and secret with `ses:SendEmail` only, and one of four regions (us-east-1, us-west-2, eu-west-1, eu-central-1). One call per recipient.
- **Mailgun**: API key, sending domain and region (US or EU). One call per recipient.

Pace: the send runs once a minute within a few seconds of work. Mailgun and Amazon SES send about 1,560 messages an hour (26 a minute); a list of 20,000 takes about 13 hours. Postmark gets the post once per issue, as a Postmark template the plugin creates and deletes when the issue is done, and each message carries only the reader's own links, so a request holds many readers for a typical number of links (a post with very many links fits fewer readers per request): expect about 700 messages a minute or more on a quiet site, a list of 20,000 in about 30 minutes. If Postmark refuses the template, the issue is sent with the whole post in every message, at the order of a hundred messages a minute. Readers come first: the send backs off when it had to wait for a slot (it does less that minute or waits for the next one) and finishes later. The plugin runs up to 5 instances, up to 160 MiB of memory at worst. A message whose outcome is unknown (the server stopped during a Postmark call) is looked up at Postmark a few minutes later and sent again only if Postmark has no trace of it (messages older than 30 days are not looked up). A post whose single Postmark message would exceed 384 KiB is refused when you plan or test-send it. Site mail is limited by the quota above.

The **sender email** must be verified with the provider you use; it is the From address for Postmark, Amazon SES and Mailgun. Site mail always sends from the site's own identity.

### DNS setup (yours, at the provider)

The plugin has no domain wizard. In your DNS and your provider's dashboard, set up for the sending domain:

- **SPF**: add the provider's include to the domain's SPF record.
- **DKIM**: publish the DKIM records the provider gives you and wait until it shows the domain as verified.
- **DMARC**: publish a `_dmarc` record (start with `p=none` and a report address, tighten it later).

### Webhooks

Bounces and complaints keep your list clean: the plugin adds those addresses to the suppression list and never mails them again. Set the webhook at your provider (replace `example.com` with your site):

- **Postmark**: `https://example.com/p/members/hooks/postmark/<secret>`. Make the secret with `openssl rand -hex 32` and save the same value in **Postmark webhook secret** (at least 32 characters). Enable bounce and spam complaint events.
- **Mailgun**: `https://example.com/p/members/hooks/mailgun`. Save the account's HTTP webhook signing key in **Mailgun webhook signing key**. Enable permanent failure and complaint events. The signature, its age and a token already seen are checked.
- **Amazon SES**: create an SNS topic, send SES bounce and complaint notifications to it, subscribe `https://example.com/p/members/hooks/ses` over HTTPS and save the topic's ARN in **Amazon SNS topic ARN**. The plugin confirms the subscription only for that topic and checks the signature of every message against Amazon's certificate.

The plugin switches the provider's own open and click tracking off. If a webhook still delivers open or click events they count once per message.

### Email lists

A new site, and a site upgraded to this version that has no list, gets a default list named **Newsletter**; on upgrade the existing active members join it. New members join every list marked **New members join it**. The owner manages lists in **Members > Emails**: create, rename (with an optional description of up to 300 characters, shown under the list name on the welcome and account pages) and delete. A list cannot be deleted while an email to it is planned or sending, and the last list cannot be deleted at all: with no list, "Everyone" would again include readers who opted out. A saved segment of a deleted list matches nobody.

### Welcome email

On by default (**Send a welcome email**). A member who confirms a signup through the form gets one welcome email, once, on the next minute's run: the welcome text, your postal address and an unsubscribe link. Members confirmed before this version, added by an admin or imported get none. The double opt-in confirmation mail is not changed.

### Unsubscribe

Every issue and welcome email has an unsubscribe link at `/p/members/unsubscribe`. Newsletter issues sent through Postmark, Amazon SES, Mailgun or (on a host that accepts mail headers) site mail also carry `List-Unsubscribe` and `List-Unsubscribe-Post` headers (RFC 8058), so a mail app offers one-click unsubscribe. A GET on the link shows a confirmation page, in the same plain page style as the other plugin pages; only a POST (the mail app) or the page's button unsubscribes, so link scanners cannot do it. An unsubscribed member leaves every list and gets no more issues.

### Episodes

An entry with an `audio` field starts its email with its episode and season numbers (when it has them) and a **Listen** button that goes to the entry's page. For an entry on your own site the button is a tracked link like any other. An entry is mailed once, as for a post.

### Tracking and privacy

- **Count opens and clicks** (`track_opens`, on by default): adds a one-pixel image served by your own site and turns links to your own site into redirects through it. Off, the email has plain links and no image, and nothing is counted.
- Links to other sites are never tracked. The provider's own tracking is off. No third-party tracker is added.
- Opens are approximate: mail apps that preload images count as an open.
- The redirect only ever goes to a path of your own site that was in the issue; it is not an open redirect.

### Data that leaves the site

Only to the provider you chose: each recipient's email address and the rendered email, with a random send code so a bounce can be matched to its send. Nothing else, and nothing to any other party. The suppression list stores a keyed hash, not the address. Send logs are kept 13 months and webhook ids 30 days (see Data kept).

## Podcast feed

The plugin serves a podcast feed at `/p/members/podcast.xml` (RSS 2.0 with the `itunes`, `content` and `podcast` namespaces). It lists the published, public entries of the content type named on the **Podcast** tab (default `episode`), newest first, or oldest first for a serial show. An entry that is not public never appears in the feed, its notes, its counts or the feed check, whatever the tier or the access setting.

- **Rebuilt** within seconds of a publish, an update or a delete of an entry, by a feed request that finds new entries which arrived without an entry event (command line, seed content), checking at most once every 10 seconds for the whole site, by a full walk of the type when an import completes, and by an hourly walk of the type that also drops entries that were deleted, unpublished or moved to another type.
- **Served whole** with an `ETag`; a repeat request with `If-None-Match` answers `304` with no body. The site's cookie rules make core mark the response private, the `ETag` still works.
- **Episodes** carry the entry's imported ID byte for byte as the `guid` (else `urn:uuid:<entry id>`), the audio as the enclosure with its size and type (the entry's own `audio_bytes` and `audio_type`, else the media library), duration, episode and season numbers, episode type, explicit flag, image, a transcript link, and up to 12 guests as `podcast:person`. Show notes are cut at 4,000 characters on a tag boundary; the full notes stay on the page.
- **The Podcast tab** shows for the owner and editors; only the owner saves. It edits the show (title, description, author, owner e-mail, Apple category, language, explicit, order, artwork, support link, feed lock and the address to move to), sets **Item author from field** (`author_field`: the entry field whose text becomes each item's `itunes:author`; empty = only the show author; changing it rebuilds the stored items in the background), shows the feed address and the submit links, and runs the **feed check**: artwork size and shape, category from the Apple list, owner e-mail, language, at least one episode, audio size and type of every episode, notes length, duplicate IDs and the site address. The owner e-mail is public in the feed: use a role address.
- **No directory links**: the plugin does not link to or list directories; submit the feed address in each directory yourself.

### Private feeds

A member with a paid or complimentary plan gets a private feed of their own: **Your private feed** on `/account`, shown once the plan holds (paid, trialing, past due inside the grace days, cancelled until the period ends, or a current complimentary plan). It is made the first time they open the page. The block and the link appear only once the site has an episode with an access level; a site that never uses the Podcast tab shows neither and stores no link.

- **What is in it**: the public episodes, the members and paid ones and the episodes of the member's tier. Course enrolments do not unlock episodes. The channel carries `itunes:block`, so directories do not list it.
- **When support ends**: the feed answers with one item, "Your support has ended", linking to `/subscribe`, and no audio.
- **Private audio**: an episode whose audio is a private library file (in a private folder, or attached as private; the file has no public address) is signed for the member: the entry's `audio` field names the file by its media id, by its file name alone (`ep1.mp3`), by a site path ending in the file name, or by an address on this site's own host. An address on another host is never matched to a private file. Each fetch of the private feed puts a link that lasts 24 hours (`/-/pm/...`, Range works) in the enclosure, after the member's plan was checked. The public feed leaves the enclosure out, and the feed check warns about a public episode whose audio is private. The size and type come from the library when the entry has none (a file name or path is looked up only then). The private feed answers with an `ETag` that changes every 12 hours, so an app never keeps a link with less than 12 hours left, and the stored feed never holds a link. If the host cannot sign (the `media.private` grant is missing, or the host has no link secret), the episode has no enclosure in the private feed instead of a public address; if only some files cannot be signed (deleted or no longer private), only those lose the enclosure. A public file keeps its address and stays reachable by anyone with it: put the audio in a private folder.
- **Cores**: core v1.5.11 already signs files in a private folder once the plugin holds the `media.private` grant, which the owner approves on update. Private attachments need core v1.5.12.
- **Adding it**: three links open Apple Podcasts, Overcast or Pocket Casts with the address filled in, and a field holds the address to copy. None of it needs JavaScript.
- **Make a new link**: the button on `/account` replaces the link; the old one stops working at once and answers 404.
- **For the owner**: Members > Podcast > Private feeds shows how many live links there are (a lapsed member's link counts until it is revoked or pruned) and lists the ones that look shared, which are links fetched by more than 6 different apps in 7 days. **Revoke** ends a link; that supporter gets a new one the next time they open `/account`. The list shows the address masked.
- **What is counted**: per link and day, the fetches by app name hash. No address and no full User-Agent is kept, for 90 days (see Data kept). Responses are `Cache-Control: private, no-store`.
- **Routes**: the feed is `GET /podcast/{file}`. Making a new link is a field of `POST /prefs`, and the owner's list and Revoke are `/admin/members?view=podcast_feeds` and `view=podcast_feed_revoke`, because a plugin has at most 64 routes.

## Feed only

Turn **Member sign-in and accounts** off in the plugin settings to use members for its public podcast feed alone. The setting is on by default, so a site that never touches it behaves as before.

- **What turns off**: `/subscribe`, `/signin`, `/welcome` and `/account` redirect to `/`. The routes for sign-in, signup, sign-out, saving, preferences, export, checkout, portal, course enrolment, withdrawal, session and private feeds answer 404. The plugin adds nothing to the enrolment, course and directory pages, and sets no cookie, not even `ref`.
- **What stays**: `GET /p/members/podcast.xml`, the Stripe webhook, unsubscribe and newsletter links, and the admin page. The Members, Tiers and Emails tabs show "Sign-in is off: this site uses members for its feed only".
- **Your pages**: remove the signup and gate blocks (`members_signup`, `members_gate`) from your pages; they would still show a form that posts to a route that answers 404.
- **Data**: no member rows are created and no visitor data is kept.

## Import members

The **Import** tab (owner only) moves a member list in from another platform. Do the steps in this order.

1. Connect the same Stripe account the old platform used (see Stripe setup). The key also needs read access to Customers and Subscriptions. The tab's Stripe line comes from a live check of the key: if Stripe refuses it, the tab says so and a dry run that meets the refusal stops until the key is fixed (a check left unfinished shows as "Stripe check not finished"). Without a key the tab says "Connect Stripe to match paid subscribers" and paid rows show as "not checked"; they are imported as free.
2. Export the list from the old platform: a Platform S export, a Platform G members export, or any CSV (choose **Generic** and say which column holds the address, and optionally the name, note, status, Stripe customer id, comp end date, labels and tier). The page picks the preset from the header. If the file picker does not open in the admin frame, paste the file's text into the box under it.
3. Press **Check file**. This is a dry run: nothing is written to your members. The page parses the file itself and sends it in chunks. Paid rows are matched read-only in Stripe (by customer id, then by address, then the subscription's price against your tiers); nobody is charged and no subscription is changed. A paid row with no match is imported as free and listed to check. Unsubscribed and bounced rows go to the suppression list as hashes and are never mailed. Duplicates are merged. Rows already on the site are left as they are (labels are added), except that a paid row of a member who has no plan yet is matched in Stripe too and its plan is written when you import, unless a payment event gave the member a plan first. The plans are written from the Stripe read of the check, so an import refuses a check older than 24 hours: check the file again. Invalid addresses are skipped. At most 100,000 rows per file; split a larger one.
4. Read the counts. **Download dry-run CSV** loads the rows with their outcome into a box and shows the address to open in a new tab. Columns: `line,email,outcome,tier,stripe_status,check`.
5. Press **Import N members** and stay on the page until it ends. It is safe to retry: a repeat, or a retry after an error, changes nothing that was already imported.

Imported members get no welcome email. Each one gets a consent record (how: import, with the file name and the date). An imported subscription keeps following Stripe: renewals, failed payments and cancellations apply as for any other. Revenue counts each paid member at the price of their tier for the interval (see Dashboard), so an imported subscription on a different price counts at the tier price.

Settings: `import_default_tier` (the tier for paid rows that Stripe cannot place and for comps without a tier) and `reconcile_mode` (`dry`, the default, reads Stripe in the dry run; `off` makes no Stripe call at all).

**Then stop the old platform's fee.** The old platform may keep taking a fee on payments that now belong to this site.

1. Check in the Members tab that the paid members are there with the right tier, and work through the rows the dry-run CSV marked to check.
2. In the old platform, turn off its paid subscriptions or disconnect its Stripe connection. Do not cancel the subscriptions in Stripe: that ends the members' billing and this plugin follows it.
3. After the next renewal, look at the payment in Stripe and confirm it was not split with the old platform. If it was, ask the old platform's support to stop its fee on the moved subscriptions.

## Dashboard

The **Dashboard** tab (owner only) shows:

- **Members**: confirmed members, with the number who joined in the last 30 days.
- **Paid**: members with a live paid plan, with the change over 30 days. Complimentary plans are not counted.
- **MRR**: monthly recurring revenue of active and past-due subscriptions, from the tier's price for the member's interval (an annual price divided by 12). Comps and trials are left out. Other currencies get their own line and are not converted. It reads "estimated" when a subscription's billing interval is unknown. It uses the tier's price, not what Stripe actually bills.
- **Monthly churn**: paid members who ended in the last 30 days, divided by paid members at the start of that window. A plan counts when its subscription is canceled; unpaid alone and never-paid (incomplete) subscriptions do not, and neither does a plan that had already ended when it was imported. A trial that is canceled without payment counts in this version. History begins at install, so it shows "-" until 30 days of snapshots exist.
- **Free to paid, 90 days**: of the free signups in the last 90 days, the share that is paid now. Imports and checkout signups are left out.
- **Members, last 12 weeks**: one bar per week, the dark part is paid.
- **Posts**: signups and paid members per post, by the page the signup form was on, and the share of the post's emails that were opened ("-" for a post never emailed), plus opens and clicks per issue.
- **Signup sources**: how members arrived: search, direct, social, other newsletters, shared links, import, added by you, other. The arrival label comes from the site's own visit tracking when the signup form is posted, needs a core version that sends `hm_attr`, and is known only for signups from this version on. Until a signup has one, the line shows on-site forms, import, added by you and checkout instead. Page traffic lives in Analytics.

Counts are taken hourly into one snapshot row per UTC day (see Data kept). Imported paid members count as new paid on the import day.

## Members CSV

Owners and editors can open `/api/v1/p/members/admin/members.csv`. The admin page shows this address to copy, because its frame cannot download. Columns:

- `id`: the member number.
- `email`: the address.
- `name`: the name, if any.
- `note`: the team's note.
- `subscribed_to_emails`: `true` when the member is active and on at least one email list.
- `complimentary_plan`: `true` while a complimentary plan is active: its end date is in the future, or it has a tier and no end.
- `stripe_customer_id`: the Stripe customer id of a paying member, otherwise empty.
- `created_at`: when the member joined, in UTC (RFC 3339).
- `deleted_at`: empty in this version.
- `labels`: the labels, joined with commas.
- `tiers`: the tier slugs the member holds now (plan or complimentary), joined with commas.
- `courses`: the keys of the courses the member is enrolled in now, joined with commas.
- `courses_finished`: the keys of the courses the member has a certificate for, joined with commas.

A text cell that starts with `=`, `+`, `-` or `@` gets a leading quote so a spreadsheet does not run it. The file is limited to about 900 KiB; a bigger list is refused with an "export too large" answer.

## People CSV

Owners and editors can open `/api/v1/p/members/admin/members.csv?view=people` (add `tier=<slug>` or `group=<age group>` to narrow it). One row per person. Columns:

- `person`: the person's name.
- `date_of_birth`: the date of birth, if given.
- `age_group`: the age group on the cut-off date.
- `membership_tier`: the tier name.
- `payer` and `payer_email`: who holds the membership.
- `paid`: `yes` while the payer's plan is current.
- `photo_consent` and `parental_consent`: `yes` or `no`.
- `conduct_version`: the code of conduct version accepted, 0 for none.
- `details`: what is missing, or `complete`.
- One column for each registration question asked of each person that is not sensitive.

The roles in **Who may open sensitive details** also get `emergency_name`, `emergency_phone`, `medical_notes` and a column for each sensitive question, and each such file writes one log row per person. Other roles get the columns above only and nothing is logged. Cells are quoted like the Members CSV. A list over 1,000 people is refused: narrow it by tier or group.

## Limits

- Sign-in and signup mails: 5 requests per address per hour. The page answers the same way whether or not the address is a member. The counters are database rows updated in one step per request, so concurrent requests are all counted. When a counter cannot be updated, the request is refused with the same answer: nothing is sent or stored.
- Sign-in, sign-up and course enrolment requests: 30 per visitor address and hour (setting `signin_per_address_hour`, 0 turns it off), counted from the address key the host gives with the `client.key` permission. Past the limit the page answers the same and sends no mail. It is on top of the 5 per email address. A visitor on IPv6 can change address inside their network for free, so the whole network (the /64, from the host's network key) is also limited, to four times the setting (120 an hour by default). A school or office behind one network address shares one limit, so raise the setting before a cohort starts from one room. Without a key from the host (an older host) only the per-email and site-wide limits apply.
- Mail quota: the host lets the plugin send 360 mails an hour with a burst of 10. A cohort that signs in or finishes within a minute hits the burst. A sign-in or confirmation mail, a receipt or a certificate mail that the host refuses with `rate_limited` is kept and sent again by a one-minute job, five at a time, until it expires: sign-in and confirmation links after 10 minutes (their link works for 15), receipts and certificates after 24 hours. At most 500 mails wait, and the oldest go first. A mail that fails for another reason is tried up to three times in all, then dropped. Ask the site host to raise the plugin mail quota (3600 an hour gives a burst of 100) before a big start.
- Mail to addresses that are not active members yet (new signups and pending confirmations): a third of the plugin's mail quota per hour for the whole site, at least 1 (120 when the host does not report the quota; the default quota is 360). Over that, the page answers the same, nothing is stored and no mail is sent, so the rest of the quota stays for the sign-in links of members.
- The hourly clean-up deletes expired rows in batches of 1000 for up to 6 seconds in total, shared between the kinds of row, and continues the next hour.
- A course or lesson page reads the site's published lessons once per view (up to 400) and, for a signed-in member, their enrolment and progress in one query.
- Pages of a members site that live under `/courses/` are not kept in the page cache, as the course pages are not.
- The Members CSV holds up to about 900 KiB.
- The admin list shows 50 members per page.
- Newsletter sending is paced as described in Newsletter: Mailgun and Amazon SES about 1,560 messages an hour, site mail within half of the mail quota.
- A members-only post checks the visitor's session once per request, in at most 1 second; any doubt or error shows the teaser, never the full post. A paid or tier post also reads the member's plan from the database in that call, and never calls Stripe.
- The podcast feed is kept under 4 MiB as the host measures it, with `<`, `>` and `&` counted as 6 bytes each (the oldest episodes are left out and the check says so). One episode takes at most 48 KiB: over that it loses its full HTML notes and keeps the plain description. Show notes are cut at 4,000 characters and an episode lists at most 12 guests. A save of the Podcast tab with another type reads the first episodes at once; the hourly walk finishes the rest.
- A feed request may also cost one list of the newest entries and the rebuild of what it finds, at most once every 10 seconds for the whole site and within 2 seconds; the stored feed is served whatever that check does.
- A private feed shares the 4 MiB cap of the public one. It is not cached: a poll whose `If-None-Match` still matches costs one small count query and a fetch counter write, and any other poll reads the feed from the database and rebuilds it. A feed link is anonymous and not rate limited.
- Calls to Stripe from a page request (tier sync, Checkout, billing portal) wait at most 8 seconds in total.

## Security notes

- **Backups and private feed links.** The key that derives the private feed links is kept in the plugin's database next to the nonces in `podcast_tokens`. A copy of that database (a backup or a dump) therefore holds what is needed to rebuild every live feed link. Treat backups as secrets. Sign-in sessions are different: only their hashes are stored.
- **The sign-in link on the page.** Opening the emailed link moves the token to `/signin?t=...`, where a Continue button uses it. The link is not used up until Continue is pressed (so mail scanners cannot burn it), and it works for 15 minutes. While the page is open, the address with the token is visible to scripts on that page and to the browser history. A plugin cannot set response headers on a page, so this version cannot send a no-referrer policy for it. If the site runs analytics or tag-manager scripts, leave the query string of `/signin` out of what they collect.
- **Equal answer, not equal timing.** Sign-in and signup give the same answer for every address, but a known address takes longer (it stores a token and sends a mail). Someone who measures response times can tell a member from a stranger. This version does not hide that.
- **Same-site check and host names.** A sign-in, sign-up or enrolment post from another site is refused. Only the host of the `Origin` is compared with the site address, as punycode, so a site address stored as `bücher.example` and the `xn--bcher-kva.example` a browser sends are the same host. The plugin cannot read the other host names or aliases of a site, so a site served under a name other than its site address refuses posts from that name: set the site address to the name visitors use.
- **Per-address limit.** The limit of 5 requests per address and hour is counted for anyone who asks, so a third party can use up an address's requests for the hour and the owner of that address then gets no link until the next hour. The page still shows the same notice. The counter cannot be switched off by filling a store with other addresses, so the limit does bound how many mails one address can be sent per hour.

## Build

From the repository root: `scripts/build-plugin.sh plugins/members`.

## License

Apache-2.0.
