# members

Members, paid subscriptions and newsletters: email sign-in, free and paid tiers through Stripe, a post that sends as an email, member import and a growth dashboard.

This version builds the free-member part: visitors sign up with their email address and a recorded consent, sign in with a single-use link (no password), keep a small account with saved posts and email preferences, and download their own data. The site team gets a Members tab with search, labels, a manual add, a complimentary-until date and a CSV export. It also sends a post as an email to the readers you choose (see Newsletter). Paid plans and import arrive in later versions.

## Use

1. Install the plugin from Admin > Settings > Plugins and grant the permissions it asks for.
2. Make sure the site can send mail and that its site address is set, so the links in the mails are absolute.
3. Open the plugin's **Settings** tab and fill in the sender name, the postal address and, if you like, a welcome text.
4. Put the signup form where you want it: add a **members_signup** section to a page.

The plugin owns four page paths:

- `/subscribe`: reserved for a later version; nothing is shown there yet.
- `/signin`: the sign-in form, the "check your email" notice and the Continue button of the emailed link.
- `/welcome`: where a member lands after signing in, with the welcome text and their email lists.
- `/account`: the member's plan, email lists, saved posts, a link to download their data, and Sign out.

Create these pages with a section of the matching type (`members_signin`, `members_welcome`, `members_account`), or add a text block with the anchor `members` and the plugin fills it. A theme can put a Save button on a post with the `plugin/members/save` partial, called with a value that holds the post's `id` and `path`, or with a plain form that posts `entity_id` and `return_to` to `/p/members/save`.

The pages work without JavaScript.

### Members-only posts

The plugin is the site's access provider. In the post editor, **Who can read this** offers Public and Members. A visitor with a confirmed, active sign-in reads a Members post in full; everyone else sees the teaser (the part before the cut). The page of a signed-in visitor is not stored in the shared page cache. Paid and tier choices arrive with the paid part, and so does a sign-in prompt at the cut: until then a visitor who is not granted sees the teaser only. A theme can add a `members_gate` section to show its own prompt there.

## Settings

- **Sender name**: signs the sign-in and confirmation mails. It appears in the mail body.
- **Sender email**: shown in the mail footer as the contact address.
- **Reply-to address**: printed in the mail body as the address to write to.
- **Postal address**: printed in the footer of every mail the plugin sends.
- **Confirm new signups by email**: on by default. A new signup stays pending until the link in the confirmation mail is opened.
- **Delete inactive unsubscribed members after (months)**: 1 to 24, default 24.
- **Welcome text**: shown on the page a member lands on after signing in, and used as the text of the welcome email.
- **Send a welcome email** and **Welcome email subject**: see Newsletter.
- **Newsletter provider** and the keys, regions and domains of each provider, **Count opens and clicks** (`track_opens`) and **Newsletter footer text**: see Newsletter. Keys are write-only and visible to the owner only; the Emails tab never shows them.

The From address of every mail is the site's own mail identity; a plugin cannot set it.

## Permissions

- `db`: stores members, consents, sign-in tokens, sessions, saved posts and events in the plugin's own tables.
- `kv`: declared now, used by later versions. The request counters are in the database, not in kv, so a full kv store cannot switch the limits off.
- `settings`: reads its own settings.
- `mail.send`: sends the confirmation and sign-in mails, the welcome email and, with site mail as the provider, newsletter issues.
- `entities.read`: finds the title of a saved post and the site address.
- `log`: writes a step name and an error code when something fails; never an address, token or cookie value.
- `terms.read`: resolves a tag segment of the newsletter to the posts that carry the tag.
- `http.fetch`: posts newsletter batches to the email provider you chose and fetches the signing certificate of Amazon SNS messages. It reaches only the provider hosts the manifest lists. Declared for Stripe too, which a later version uses.
- `builder.data`: answers the `access_options` source, which lists the choices of the post editor's "Who can read this" setting (see Use). It reads nothing and returns no member data.

## Data kept

Every row belongs to one member and is deleted with the member, except the request counters and suppressions at the end of this list.

- **Members**: email address, name, note, status, how they arrived (the page they signed up on), when they joined, confirmed and were last active, and an optional complimentary-until date. Kept while the member is active. Unsubscribed or lapsed members with no activity for `retention_months` months (default 24) are deleted. Unconfirmed (pending) members are deleted after 30 days.
- **Consents**: the wording version, the page, how the consent was given (form, admin or import), whether it was confirmed and when. This is the proof of consent; it goes with the member.
- **Sign-in tokens**: a hash only, never the token. They work once and for 15 min, and are deleted after that.
- **Sessions**: a hash of the cookie value only, valid for 30 days and renewed while the member is active. Expired sessions are deleted hourly.
- **Email lists and labels**: which lists a member is on and which labels the team gave them.
- **Saved posts**: the id of each post a member saved.
- **Events**: sign-up, confirmation, sign-in, preference and export events with a short reference, for the member's own export.
- **Send logs**: one row per email sent to a member (which issue, the state, when it was opened or clicked). Deleted after 13 months, or with the member.
- **Welcome record**: one row per member who got the welcome email. Deleted with the member.
- **Webhook ids**: the ids of provider events already handled, so a repeat does nothing. Deleted after 30 days.
- **Suppressions**: a keyed hash of each address that bounced, complained or unsubscribed, never the address. Kept until the owner removes the row, so a refused address stays refused.
- **Request counters**: for the limits below, one row per address and hour (and one for the site-wide count of new-address mails). The row holds a keyed hash of the address that changes every hour, never the address, and a count. Rows of past hours are deleted by the hourly clean-up, so a row lives at most about two hours.
- **Cookies**: `s` is the session. `ref` (30 days) holds one coarse arrival label such as search or social, never a URL; it is read at signup and kept on the signup event.

A member can download their profile, consents, lists and labels, saved posts and events from `/account`. The send logs and the welcome record are not in that file; the site team can give them on request. This version has no route that deletes a member: only the retention rules above remove members, and an active member is kept until a later version adds deletion. Data is never sold. Nothing leaves the site except what the Newsletter section lists, to the email provider the owner chose, and to the payment provider in a later version.

## Newsletter

A post can go out as an email. In the **Emails** tab (owner and editor) pick a post, choose **Don't send**, **Send now** or **Send when published**, choose who gets it, send yourself a test and press Save. A paid or tier post sends the full text to readers who may read it and the preview with a subscribe link to everyone else. Until the paid part arrives, the Paid segment is empty and every reader of a paid post gets the preview.

An issue needs a **postal address** in Settings before the first send; without it the tab says "Send blocked: set a postal address in Settings first." and Save is off. One issue goes out per post.

### Providers

Choose one under **Newsletter provider**. Keys are write-only settings that only the owner can read or change; an editor can plan and test but never sees a key.

- **Site mail** (default): the site's own mail identity and its hourly quota (the Permissions tab shows it, default 360). The newsletter and the welcome email use at most half of it, so the other half stays for sign-in and confirmation links. It cannot add a List-Unsubscribe header, so the unsubscribe link is in the body only. Use it for small lists within the quota.
- **Postmark**: server token, message stream (default `broadcast`), batches of up to 500. The best choice for large lists.
- **Amazon SES**: access key id and secret with `ses:SendEmail` only, and one of four regions (us-east-1, us-west-2, eu-west-1, eu-central-1). One call per recipient.
- **Mailgun**: API key, sending domain and region (US or EU). One call per recipient.

Pace: the send runs once a minute within a few seconds of work. Mailgun and Amazon SES send about 1,560 messages an hour (26 a minute); a list of 20,000 takes about 13 hours. Postmark sends about 250 to 800 a minute, depending on the length of the post and Postmark's response time (a minute's send is built and sent in batches of about half a megabyte); a list of 20,000 takes about 25 to 80 minutes. For a large list use Postmark. Site mail is limited by the quota above.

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

### Welcome email

On by default (**Send a welcome email**). A member who confirms a signup through the form gets one welcome email, once, on the next minute's run: the welcome text, your postal address and an unsubscribe link. Members confirmed before this version, added by an admin or imported get none. The double opt-in confirmation mail is not changed.

### Unsubscribe

Every issue and welcome email has an unsubscribe link at `/p/members/unsubscribe`. Mail sent through Postmark, Amazon SES or Mailgun also carries `List-Unsubscribe` and `List-Unsubscribe-Post` headers (RFC 8058), so a mail app offers one-click unsubscribe. A GET on the link shows a confirmation page; only a POST (the mail app) or the page's button unsubscribes, so link scanners cannot do it. An unsubscribed member leaves every list and gets no more issues.

### Tracking and privacy

- **Count opens and clicks** (`track_opens`, on by default): adds a one-pixel image served by your own site and turns links to your own site into redirects through it. Off, the email has plain links and no image, and nothing is counted.
- Links to other sites are never tracked. The provider's own tracking is off. No third-party tracker is added.
- Opens are approximate: mail apps that preload images count as an open.
- The redirect only ever goes to a path of your own site that was in the issue; it is not an open redirect.

### Data that leaves the site

Only to the provider you chose: each recipient's email address and the rendered email, with a random send code so a bounce can be matched to its send. Nothing else, and nothing to any other party. The suppression list stores a keyed hash, not the address. Send logs are kept 13 months and webhook ids 30 days (see Data kept).

## Members CSV

Owners and editors can open `/api/v1/p/members/admin/members.csv`. The admin page shows this address to copy, because its frame cannot download. Columns:

- `id`: the member number.
- `email`: the address.
- `name`: the name, if any.
- `note`: the team's note.
- `subscribed_to_emails`: `true` when the member is active and on at least one email list.
- `complimentary_plan`: `true` while a complimentary-until date is in the future.
- `stripe_customer_id`: empty in this version.
- `created_at`: when the member joined, in UTC (RFC 3339).
- `deleted_at`: empty in this version.
- `labels`: the labels, joined with commas.
- `tiers`: empty in this version.

A text cell that starts with `=`, `+`, `-` or `@` gets a leading quote so a spreadsheet does not run it. The file is limited to about 900 KiB; a bigger list is refused with an "export too large" answer.

## Limits

- Sign-in and signup mails: 5 requests per address per hour. The page answers the same way whether or not the address is a member. The counters are database rows updated in one step per request, so concurrent requests are all counted. When a counter cannot be updated, the request is refused with the same answer: nothing is sent or stored.
- Mail to addresses that are not active members yet (new signups and pending confirmations): a third of the plugin's mail quota per hour for the whole site, at least 1 (120 when the host does not report the quota; the default quota is 360). Over that, the page answers the same, nothing is stored and no mail is sent, so the rest of the quota stays for the sign-in links of members.
- The hourly clean-up deletes expired rows in batches of 1000 for up to 6 seconds in total, shared between the kinds of row, and continues the next hour.
- The Members CSV holds up to about 900 KiB.
- The admin list shows 50 members per page.
- Newsletter sending is paced as described in Newsletter: Mailgun and Amazon SES about 1,560 messages an hour, site mail within half of the mail quota.
- A members-only post checks the visitor's session once per request, in at most 1 second; any doubt or error shows the teaser, never the full post.

## Security notes

- **The sign-in link on the page.** Opening the emailed link moves the token to `/signin?t=...`, where a Continue button uses it. The link is not used up until Continue is pressed (so mail scanners cannot burn it), and it works for 15 minutes. While the page is open, the address with the token is visible to scripts on that page and to the browser history. A plugin cannot set response headers on a page, so this version cannot send a no-referrer policy for it. If the site runs analytics or tag-manager scripts, leave the query string of `/signin` out of what they collect.
- **Equal answer, not equal timing.** Sign-in and signup give the same answer for every address, but a known address takes longer (it stores a token and sends a mail). Someone who measures response times can tell a member from a stranger. This version does not hide that.
- **Per-address limit.** The limit of 5 requests per address and hour is counted for anyone who asks, so a third party can use up an address's requests for the hour and the owner of that address then gets no link until the next hour. The page still shows the same notice. The counter cannot be switched off by filling a store with other addresses, so the limit does bound how many mails one address can be sent per hour.

## Build

From the repository root: `scripts/build-plugin.sh plugins/members`.

## License

Apache-2.0.
