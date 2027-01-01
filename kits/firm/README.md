# firm kit

Sets a site up for a law, accounting or advisory firm: practice areas (services), people, insights and a
consultation intake that leads to booking. It installs `appointments`, `form-alerts`, `subscriber-sync`,
`reviews`, `popups` and `share-buttons`, the `murasaki` theme, 15 pages and a header and a footer menu. It
needs a Hatamoto with the `kit.forms` and `kit.theme-settings` features (`sdk ^0.35`); an older Hatamoto
refuses the kit.
Plugin details: [appointments](../../plugins/appointments/README.md),
[form-alerts](../../plugins/form-alerts/README.md),
[subscriber-sync](../../plugins/subscriber-sync/README.md),
[reviews](../../plugins/reviews/README.md),
[popups](../../plugins/popups/README.md),
[share-buttons](../../plugins/share-buttons/README.md).

Needs Hatamoto v1.5.12 or later: the form fields carry autofill tokens, which core refuses below that (`forms.autocomplete`).

## What it creates

- Content type Services (`service`), addressed as `/services/<slug>`, with the list at `/services`.
  Comments are hidden.
- Two forms:
  - Consultation, in two steps: about you, then your matter. It sends the visitor on to `/book`. Step 2
    ends with a pointer to the Privacy page, the consent box, then How did you hear about us. The consent
    sentence links Privacy.
  - Newsletter. It sits on no page: add a contact_form block with the form slug `newsletter` where you
    want it.
- 15 pages: Home, Book a consultation, Book, People, Insights, About, Fees, Thanks, Contact, Client login,
  Legal notice, Complaints, Privacy, Cookies and Accessibility. Fees and the legal pages hold bracketed
  placeholders only: you replace them and have them checked.
- Header menu: Services, People, Insights, Fees, About, Client login, Book a consultation. Footer menu:
  Contact, Fees, Complaints, Legal notice, Privacy, Cookies, Accessibility.
- The six plugins and the `murasaki` theme, from the registry. The theme's header button is set to Book a
  consultation, linking to `/consultation`. A value you set yourself is kept.

Not included: sample services, people or articles, and legal texts. The kit creates pages and types, not
entries, so the lists start empty.

## What the owner ticks on the review screen

- Use Home as the homepage.
- Make `murasaki` the active theme (a fresh site does this by itself).
- `appointments` `site.scripts`, for the embedded calendar. Untick it and core drops the whole booking section, so `/book` shows only its text, with no calendar and no link.
- `popups` `site.scripts`, for the bar's script.
- Comments stay off: the kit does not use them.

## Permissions

`appointments` and `popups` get only `settings`. The other four plugins get `grant: "all"`, which leaves `events.personal` as your own tick. Every
permission the review screen marks "Handle with care" stays a separate tick.

- `appointments`: `settings`, and `site.scripts` if you tick it. It declares `site.scripts` for the
  embedded calendar. That tick is yours (`--grant appointments:site.scripts`). Without it core drops the
  whole booking section, so `/book` shows only its text, with no calendar and no link.
- `popups`: `settings`, and `site.scripts` if you tick it. It declares `site.scripts` for the bar's
  script. That tick is yours (`--grant popups:site.scripts`).
- `form-alerts`: `forms.read`, `settings`, `http.fetch`, `db` and `log`. Hosts: `hooks.slack.com`,
  `api.telegram.org`, `chat.googleapis.com`, `*.logic.azure.com`,
  `*.environment.api.powerplatform.com`.
- `subscriber-sync`: `forms.read`, `settings`, `http.fetch`, `db` and `log`, and `events.personal` if you tick it. Hosts:
  `*.api.mailchimp.com`, `api.brevo.com`, `connect.mailerlite.com`, `api.kit.com`. `events.personal`
  only matters with the cart plugin, which this kit does not install.
- `reviews`: `settings`, `http.fetch`, `db`, `builder.data` and `log`. Hosts: `places.googleapis.com`,
  `api.trustpilot.com`.
- `share-buttons`: `settings`.
- Plugin data: what each plugin README lists. If a number here differs from a plugin README, the
  plugin README wins.

A fresh install sends nothing to a mailing tool until you set `forms` in `subscriber-sync`.

## After applying

1. Fill in the business profile: name, type (`LegalService` or `AccountingService`), offices, phone and
   hours. In the `murasaki` theme settings, set the Regulator line (`regulator_line`, up to 200
   characters, empty hides it), for example "Regulated by the [regulator], number [number]".
2. Set up the Person type. Open Settings > Content types > Person, set the URL pattern to
   `/people/{slug}` first (until you do, a person is at `/author/{slug}`), then add these fields:

   | Key | Type | Label |
   |---|---|---|
   | `qualifications` | text | Qualifications and admissions |
   | `education` | text | Education |
   | `languages` | text | Languages |
   | `office` | text | Office |
   | `practice_areas` | list of text, one service name per line, as written on the service | Practice areas |
   | `booking_link` | text, a cal.com or calendly.com link | Booking link |

   `practice_areas` must be a list, one service name per line: a single text value shows no chips and no
   area line. Tick both On the team (`on_team`) and Public profile (`public`) for each person the People
   page lists. Public profile is off by default: without it the person is not listed and the profile page
   is not found. A kit cannot change the built-in Person type, so this step is yours.
3. Open `appointments` settings and set `link` (a Cal.com or Calendly address). Consult types and fees
   live there. `button_label` is optional. Tick `site.scripts` for the embedded calendar.
   Until `link` is set, `/book` shows its text only; the text tells the visitor you will contact them. The
   booking link under the calendar opens in a new tab.
4. Open the Consultation form and set the notify email (until you do, it notifies the site admin
   email), the reply-to, the practice-area options with their question blocks, and the response-time
   text ("[one working day]").
5. Replace the placeholders on Fees, Legal notice, Complaints, Privacy, Cookies and Accessibility, and
   have them checked.
6. Set the plugin settings:

   | Plugin | Setting | Value |
   |---|---|---|
   | `form-alerts` | `forms` | `consultation` (empty means all forms, so set it) |
   | `form-alerts` | `fields` | `area` and `channel`, one per line. Never `other_parties` or `summary`: empty sends every answer to the chat app |
   | `form-alerts` | `include_values` | or turn it off to send only the form name and the admin link |
   | `subscriber-sync` | `forms` | `newsletter` only, never `consultation` |
   | `subscriber-sync` | `email_field` | `email` |
   | `subscriber-sync` | `consent_field` | `consent` |
   | `reviews` | your Google place | the place to show reviews for |
   | `popups` | an optional deadline bar | your own text and dates |

   Client login: set your portal URL on that page. The newsletter is on no page: add a `contact_form`
   block with `form_slug` `newsletter` where you want it. To call Services "Practice areas", change the
   name and archive title in Settings > Content types > Services, and the header menu label. Insights
   lists the newest posts; posts keep `/blog/<slug>`.

## Data kept

- Consultation: 90 days. It stores names, contact details, the practice-area answers, any other parties'
  names in the answers, and the summary. On Hatamoto 1.5.12 or later the stored request holds no IP address,
  user agent or referrer and records the consent wording the visitor ticked. On earlier versions it still
  keeps the user agent and referrer and records no consent wording.
- Newsletter: 365 days (1 year). On Hatamoto 1.5.12 or later the stored sign-up holds no IP address, user
  agent or referrer and records the consent wording ticked. On earlier versions it keeps the user agent and
  referrer and records no consent wording.
- Notification mails to you carry every answer, other parties' names and the summary included. They stay
  in your mailbox after the 90-day deletion: delete them under your own mail retention.
- On Hatamoto 1.5.12 or later Hatamoto's own request log does not carry the IP address or user agent for
  these two forms, and the mail log masks addresses. On earlier versions both still show them. A proxy or web
  server in front of Hatamoto keeps its own log of every request, form sends included, for as long as your host
  keeps logs. The Privacy page placeholder says so; adapt the period.
- The forms ask for no ID, no tax numbers and no files.
- Plugin data: what each plugin README lists. The plugin README wins.

## Updating an existing site

Update the plugins first, and update `murasaki` to 0.5.1 or newer: an older installed `murasaki` stays as it
is and the header Book a consultation button is missing. Then apply the kit again. Pages, menus and forms that already
exist are kept as they are, never updated: new ones are created, and new menu items go in by hand. An
existing `consultation` form, for example, is kept.

If your site applied 0.1.0 or 0.1.1, make four edits by hand after updating: replace the Privacy page text
with the new retention wording, remove the link from the consent label on the consultation form, add the new
Privacy note line before the consent box, and move the consent box above "How did you hear about us".

## Apply

```
hatamoto kit apply firm --grant appointments:site.scripts,popups:site.scripts                                # fresh site
hatamoto kit apply firm --activate-theme --homepage --grant appointments:site.scripts,popups:site.scripts    # existing site
```

Add `--dry-run` to print the steps and change nothing. On a site that already has a page at
`/services`, rename or move it before you apply: the page would hide the archive.
