# agency kit

Sets a site up for a marketing, design or development agency: case studies, services, a project brief
that leads to a discovery call, and a careers section with an application form. It installs
`appointments`, `form-alerts`, `crm-sync`, `subscriber-sync`, `reviews` and `share-buttons`, the
`murasaki` theme, 13 pages and a header and a footer menu. It needs a Hatamoto with the `kit.forms` and
`kit.theme-settings` features (`sdk ^0.35`); an older Hatamoto refuses the kit.
Plugin details: [appointments](../../plugins/appointments/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[crm-sync](../../plugins/crm-sync/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[reviews](../../plugins/reviews/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type Work (`project`), addressed as `/work/<slug>`, with the list at `/work`.
- Content type Services (`service`), addressed as `/services/<slug>`, with the list at `/services`.
- Content type Roles (`job`), addressed as `/careers/<slug>` and listed on the Careers page. Each role
  is marked up as a JobPosting with the site organisation as the hiring organisation.
- Four forms:
  - Brief: project type, company, budget and more, with an optional RFP file. It sends the visitor on
    to `/book-a-call`.
  - Application: for a role, with a CV file. It sends the visitor on to `/thanks`.
  - Contact.
  - Newsletter. It sits on no page: add a contact_form block with the form slug `newsletter` where you
    want it.
- 13 pages:
  - Home, with the hero, selected work, services, testimonials and a call to action.
  - Start a project, with the Brief form.
  - Book a call, with the `appointments` block, the next step after the brief.
  - Thanks, shown after an application.
  - About, with figures and the team.
  - Process, the steps of a project.
  - Careers, with the open roles.
  - Apply, with the Application form.
  - Contact.
  - Privacy, Applicant privacy, Terms and Accessibility, with draft text you replace.
- Header menu: Work, Services, About, Insights, Careers, Start a project. Footer menu: Services, Work,
  Careers, Contact, Privacy, Applicant privacy, Terms, Accessibility. Insights points to `/blog`.
- The six plugins and the `murasaki` theme, from the registry. The theme's header button is set to
  Start a project, linking to `/start-a-project`. A value you set yourself is kept.

Not included: sample case studies, services, roles or legal texts. The kit creates pages and types, not
entries, so the lists start empty.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `murasaki` the active theme (a fresh site does this by itself).
- `appointments` `site.scripts`, for the booking embed (see Permissions).
- Comments stay off: the kit does not use them.

## Permissions

`appointments` gets only `settings`. The other five plugins get `grant: "all"`. Every permission the
review screen marks "Handle with care" stays a separate tick.

- `appointments`: `settings`, and `site.scripts` if you tick it. It declares `site.scripts` for the
  booking embed. That tick is yours (`--grant appointments:site.scripts`). Without it core drops
  the whole booking section, so Book a call shows only its text, with no calendar and no link. Tick it,
  or add your own link block to that page.
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`. Hosts: `hooks.slack.com`,
  `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com`,
  `*.environment.api.powerplatform.com`.
- `crm-sync`: `forms.read`, `settings`, `http.fetch`, `db`, `kv` and `log`. Hosts: `api.hubapi.com`,
  `*.pipedrive.com`, `*.my.salesforce.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db`, `log` and `events.personal`. Hosts:
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com`, `api.kit.com`. `events.personal`
  only matters with the cart plugin, which this kit does not install.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`. Hosts: `places.googleapis.com`,
  `api.trustpilot.com`.
- `share-buttons`: `settings`.

## After applying

1. Open `appointments` settings and set `link` (a Cal.com or Calendly address), and optionally
   `button_label`. Tick `site.scripts` for the embed.
2. In `form-alerts`, set the chat webhook and set `forms` to `brief` and `contact`, one per line.
   Applications stay out of chat. An empty `forms` means all forms, so set it.
3. In `crm-sync`, set the provider key, `forms` to `brief`, `email_field` to `email` and
   `consent_field` to `consent`.
4. Open Settings > Mail and set the mail sender and the notification recipient for briefs and
   applications (the site admin email).
5. In `reviews`, set `google_api_key` and `google_place_id`, then add a `reviews` block where you want
   the reviews (Home, for example). No kit page has one, so nothing shows until you place it.
   `share-buttons` is the same: no kit page or the `murasaki` theme shows share links by itself. Add a
   `share_buttons` block to a page, or have a theme call its partial.
6. Open Settings > Locales > Business details and fill in the organisation name and address, so the JobPosting
   and organisation markup are valid.
7. Replace the draft Privacy, Applicant privacy (it states 180 days), Terms and Accessibility text, and
   have a lawyer check it.
8. Add real case studies, with the client's permission (or tick Hide the client name). Mark up to three
   as Featured. Add a logo strip block with real logos to Home, and team photos to About.
9. Set up conversion tracking on `/book-a-call` (core Tracking settings).
10. Edit the `budget` options of the Brief form to add your currency.

Then set `subscriber-sync` `forms` to `newsletter` only (never `brief`), `email_field` to `email` and
`consent_field` to `consent`. On each role, pick the `employment_type` and the salary period.

Insights: if you move the posts to `/insights`, change their address in Settings and update the header
item.

## Data kept

- Brief: 365 days, the longest fixed period core offers (export to keep longer). It stores the visitor's IP address
  with each brief (turn this off with Don't store the visitor's IP in the form settings).
- Application: 180 days, with no IP address. The CV is private (no public URL) and is deleted with
  the submission.
- Contact and Newsletter: 365 days, with no IP address.
- The RFP file on a brief is private too, and is deleted with the submission.
- Plugin data: what each plugin README lists. If a number here differs from a plugin README, the
  plugin README wins.

A fresh install sends nothing to a CRM or a mailing tool until you set `forms` in `crm-sync` and
`subscriber-sync`.

## Updating an existing site

Update the plugins and `murasaki` first, then apply the kit again. Pages, menus and forms that already
exist are kept as they are, never updated: new ones are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply agency --grant appointments:site.scripts                                # fresh site
hatamoto kit apply agency --activate-theme --homepage --grant appointments:site.scripts    # existing site
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at `/work`
or `/services`, rename or move it before you apply: the page and the list would claim the same
address. An existing `/careers` page is kept as yours, so the kit's Careers page, with its list of
roles, is not created.
