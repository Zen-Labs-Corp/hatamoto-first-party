# jobs kit

Sets a site up as a niche job board: visitors search open jobs, apply with a CV, and sign up for job
alerts; employers buy posting credits, post a job and manage the people who applied. It uses the
`listings` plugin, plus `form-alerts`, `subscriber-sync` and `share-buttons`, the `hinata` theme, two
content types, three forms, 16 pages and a header and a footer menu. It needs a Hatamoto with the
`kit.forms` and `plugin.page-sections` features (`sdk ^0.33`), `hinata` 0.6.2 or later and `listings` 0.16.4 or later (applicant responses, CV download links, the search filters below and the fixes for job boards) and core 1.5.10 or later (private mail in the email log). Plugin details: [listings](../../plugins/listings/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content types Job (`listing`, addressed as `/jobs/<slug>`) and Company (`/companies/<slug>`). Their
  fields are listed in [CONTRACT.md](CONTRACT.md).
- Three forms: Job application (a CV as a pdf or docx file up to 10 MB, kept 180 days), Report a job
  and Contact (both kept 365 days). None stores an IP address.
- 16 pages:
  - Home: a search box, featured jobs, open jobs with a category list that shows how many jobs each
    category holds, and calls to action for job alerts and for posting a job.
  - Jobs (featured jobs first, then the search), Remote jobs and Companies.
  - Post a job, Job sent, Employers and Pricing, with the posting credits and the post form. Employers
    explains how posting works before the sign-in box.
  - Job alerts.
  - About, Contact, Report a job, Posting terms, Candidate privacy, Privacy and Cookies. The
    legal pages and About hold questions and blanks for you to fill in, not finished text. The
    other pages have finished copy you can edit.
- Header menu: Jobs, Remote, Companies, Job alerts, Pricing, Employers, Post a job. Footer menu:
  About, Pricing, Employers, Contact, Report a job, Posting terms, Candidate privacy, Privacy,
  Cookies. A location that already holds a menu is kept: add the items by hand.
- The four plugins and the `hinata` theme, from the registry.

The search text matches the job title, its summary, the company and the place. The search filters are category, workplace, employment type (several at once), seniority, a minimum
salary that matches a job's salary range, and Posted within (1 to 30 days).

Not included: sample jobs or companies, plugin settings, packages and prices, payment keys and legal
text.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `hinata` the active theme (a fresh site does this by itself).
- `listings` declares `client.key`, `site.scripts` and `forms.files.link`.
  Those are your own ticks (see Permissions).
- Comments on jobs stay off: the kit does not use them.

## Permissions

`grant: "all"` covers all four plugins. Every permission the review screen marks "Handle with care"
stays a separate tick; the plugin READMEs list the rest.

- `forms.files.link` (Handle with care): lets `listings` send links to files people upload in your
  forms, here the CV, to the employer of the job. Each link expires after 7 days and every download
  is logged on the submission. An employer who signs in gets a fresh link from the dashboard.
- `client.key`: `listings` uses it to limit sign-ups and alert requests per visitor. No address is
  stored.
- `site.scripts`: optional. With it, the Description box of the post form is a multi-line box
  (`listings` loads a small script on the post page). Without it the description is one line and the
  form still works. The map also needs it, and this kit does not use the map.

On the command line these are `--grant listings:forms.files.link,listings:client.key`. Add
`listings:site.scripts` for the multi-line description box.

## After applying

1. Add your Stripe keys and the webhook secret in the Listings settings, and set the currency, tax
   and invoices you want. Use Stripe test mode first and switch to live keys once a test payment
   works.
2. Create your packages and prices in Credits and sales. A start set: a single post for 30 days, a
   pack of 3 posts, and a featured upgrade. The prices are yours.
3. Edit the Category list of the Job type (Content > Job > category) so it names your own fields of
   work. Then make the same change in the post form's Category options (Pages > Post a job). The
   Home and Jobs pages read the live list, with counts, and need no change. Do this before the next
   step.
4. Approve the automatic posting rule under Plugins > listings > Automatic updates. You sign in
   again to confirm. Approve it again after any edit of the Job type, and after you upgrade
   `listings`. A post whose apply link points to a site no live job links to waits for you
   (`hold_new_link_hosts` in `listings`); Approve queues it. Bare domains, emails and phone numbers
   in a description are not detected, so Report a job is the backstop.
5. Read and replace the four legal pages (Posting terms, Candidate privacy, Privacy, Cookies) and
   About. Add your refund policy to the posting terms.
6. Application retention is already set: the Job application form deletes answers after 180 days.
   Change it only in that form's settings. There is nothing to do here.
7. Choose the mail sender under Settings > Email. Sign-in links, application mail and job alerts all
   go by email.
8. Set your alerts channel in `form-alerts` and your newsletter keys in `subscriber-sync`.

## Data kept

| What | Why | Kept |
|---|---|---|
| Job application: name, email, phone, CV file, profile link, note, right to work, consent | the employer reads the application | 180 days |
| Report a job: job address, reason, details, email | the owner follows up the report | 365 days |
| Contact: name, email, message, consent | answering the message | 365 days |
| CV download links | the employer opens the CV | a link in the email expires after 7 days, a dashboard link after 10 minutes; every download is logged on the submission |
| Employer accounts: email | sign in, posting, applications | until deleted on request, or 30 days after the last claim and sign-in are gone; an account that owns only closed jobs made from posts is deleted 24 months after its last activity (`contributor_retention_months`) |
| Job posts and drafts (`lst_pending`): employer, values | the post preview, the Waiting for you view and publishing | finished posts 7 days after the decision; drafts and staged posts 30 days after the last change; posts waiting for you until decided |
| Application records (`lst_enquiries`): ids only | link an application to its job | removed with the core submission |
| Sessions (`hmp_listings_sid` cookie) | keep an employer signed in | until `session_days` runs out (default 30) |
| Job alerts: email, saved search | mail new jobs | an unconfirmed alert 7 days; an unsubscribed one at once; a confirmed one 14 days after an unanswered yearly confirmation mail (sent after 12 months) |
| Credits ledger: grants, spends, amounts, Stripe references | credits left, the sales list and the books | 7 years, for accounting |
| Responses: stage and note per application | the employer sorts applicants | removed within about a day after the application is purged, and hidden at once |
| Owner copy of each application | the owner sees what was sent | in the owner's mailbox |
| Email log (Hatamoto) | proof a mail went out | no mail keeps its text (owner copy and responses included); the record keeps a masked address and metadata up to 90 days by default |
| Entry expiry: job, end date | close and renew jobs | as long as the job exists |
| Stripe event ids | ignore a replayed event | 90 days |

Card details never reach the site. Application answers are stored in Hatamoto, not in the plugin. If
a number here differs from a plugin README, the plugin README wins.

## Updating an existing site

Update the plugins and the theme first, then apply the kit again. Pages, forms, types and menus that
already exist are kept as they are: only the missing ones are added.

## Apply

```
hatamoto kit apply jobs                                       # fresh site
hatamoto kit apply jobs --activate-theme --homepage \
  --grant listings:forms.files.link,listings:client.key       # existing site
```

Add `--dry-run` to print the steps and change nothing. In the admin, the same is under Settings > Kits.
