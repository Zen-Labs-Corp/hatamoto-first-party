# SaaS kit contract

Canonical names for the `saas` kit, the `saas` site type and the saas theme. Later releases may append; never rename or renumber.

The Owner column names the part that ships each item: `saas-kit` (`kit.json`, README), `site-type-saas` (seed), `new-saas-theme` (theme), `core` (a name core owns and the kit only uses).

The kit inlines `contract/feature.json`, `contract/customer.json` and `contract/update.json` as `schemas[]` entries and `contract/forms.json` as `forms`, verbatim (`jq -S` equal). The folder is `contract/` and not `schemas/` because core's `kit pack` refuses a directory named `schemas/` in a kit; `kit pack` leaves `contract/` out.

## Decisions

- D1 Plugin ranges: `appointments`, `subscriber-sync` and `ads-conversions` are `^0.2`, the other three `^0.1`. A 0.x caret locks the minor, so each range must name the minor that is published.
- D2 Update kinds: the stored values are `new`, `improved` and `fixed`. The labels New, Improved and Fixed are the theme's display words; core has no key for enum labels.
- D3 Period switch: the first entry of `periods` is the one selected on load. Core has no default-period key, so Yearly comes first only if the owner reorders the list.
- D4 Changelog date: the date shown, sorted and fed is the entry's publish date. The `update` type has no date field.
- D5 Kit sdk: ^0.35, the highest sdk the D1 plugin ranges need; a lower value lets an older core accept the kit and fail at the plugin install.

## 1. Kit

| Name | Value | Owner | Notes |
|---|---|---|---|
| `name` | `saas` | saas-kit | |
| `title` | "SaaS product" | saas-kit | |
| `kit` | `1` | saas-kit | |
| `sdk` | `^0.35` | saas-kit | the plugin floor: subscriber-sync and ads-conversions 0.2 declare sdk ^0.35 (D1, D5) |
| `requires` | `kit.forms`, `schema.feed` | saas-kit | core feature names |
| `description` | "A product site for a software company: feature pages, pricing with a monthly and yearly switch, a changelog with a feed, a waitlist and demo booking." | saas-kit | |
| `switches.homepage` | `home` | saas-kit | owner tick |
| comments | key omitted (off) | saas-kit | no `comments` in any type |

## 2. Plugins

Each plugin is listed with `grant: "all"`.

| Plugin | Range | Owner | Notes |
|---|---|---|---|
| `appointments` | `^0.2` | saas-kit | scheduler frame on `demo-schedule`; owner ticks `site.scripts` |
| `crm-sync` | `^0.1` | saas-kit | |
| `subscriber-sync` | `^0.2` | saas-kit | |
| `form-alerts` | `^0.1` | saas-kit | |
| `ads-conversions` | `^0.2` | saas-kit | click id script after consent; owner ticks `site.scripts` |
| `popups` | `^0.1` | saas-kit | the bar; owner ticks `site.scripts` |

## 3. Content types

| Slug | Name | `url_pattern` | `archive_path` | `archive_title` | Owner | Notes |
|---|---|---|---|---|---|---|
| `feature` | Features | `/features/{slug}` | `/features` | Features | saas-kit | `contract/feature.json` |
| `customer` | Customers | `/customers/{slug}` | `/customers` | Customers | saas-kit | `contract/customer.json` |
| `update` | Changelog | `/changelog/{slug}` | `/changelog` | Changelog | saas-kit | `contract/update.json`; also `archive_crumb_label` Changelog, `feed` true, `schema_org_type` `Article` |

Archives list newest first; core has no archive sort key.

## 4. Fields

The `contract/*.json` files are the source; these tables are a reading aid.

`feature` fields:

| Name | Type | Owner | Notes |
|---|---|---|---|
| `summary` | plain text, at most 200 | saas-kit | required |
| `icon` | image | saas-kit | |
| `screenshot` | image | saas-kit | |
| `problem` | plain text, at most 300 | saas-kit | title "The problem it solves" |
| `how_it_works` | lines, at most 6, each at most 200 | saas-kit | |

`customer` fields:

| Name | Type | Owner | Notes |
|---|---|---|---|
| `company` | plain text, at most 120 | saas-kit | required |
| `logo` | image | saas-kit | no photo field, no faces shipped |
| `industry` | plain text, at most 120 | saas-kit | |
| `team_size` | plain text, at most 60 | saas-kit | for example 11-50 people |
| `quote` | plain text, at most 400 | saas-kit | |
| `quote_author` | plain text, at most 120 | saas-kit | |
| `quote_role` | plain text, at most 120 | saas-kit | |
| `results` | lines, at most 3, each at most 120 | saas-kit | for example 40% fewer late invoices |

`update` fields:

| Name | Type | Owner | Notes |
|---|---|---|---|
| `excerpt` | plain text, at most 280 (title "Summary", alias `summary`) | saas-kit | required; core builds the RSS and Atom item text from `excerpt` or the body, so a `summary` key left the feed items empty |
| `kinds` | array of enum `new`, `improved`, `fixed`, at least 1, unique | saas-kit | labels are the theme's (D2) |
| `version` | plain text, at most 20 | saas-kit | |
| `image` | image | saas-kit | |
| `feature` | plain text, at most 80 | saas-kit | a `feature` slug; the theme links `/features/<slug>` when it resolves |

The body of every type is the entry content. The `update` date is the publish date (D4).

## 5. Forms

`contract/forms.json` is the kit `forms` array (core kit.forms shape): `{slug, name, fields, settings}`. A field `id` equals its `name`. Every form: `store_submissions` `true`, `retention_days` `90`, `no_ip` `true`, `rate_limit_per_hour` `5`, honeypot on (no `honeypot_off`), no `notify_email` (a kit form notifies the site admin email). The `product_news` opt-in is a yes/no `checkbox` (not a `consent` field: core makes a consent field mandatory), optional and unticked. `ads_consent` is a second yes/no checkbox on `waitlist` and `demo` ("Share my email with advertising partners to measure ads"), optional and unticked: it is the ads-conversions consent field, apart from the newsletter tick. Textarea limits are `validation.max_length`. The kit lists `kit.forms` in `requires`.

| Slug | Name | Fields (`name`: type) | Owner | Page |
|---|---|---|---|---|
| `waitlist` | Waitlist | `email`: email (required, "Work email"); `role`: select `Freelancer`, `Founder`, `Finance team`, `Developer`, `Other`; `product_news`: yes/no checkbox; `ads_consent`: yes/no checkbox | saas-kit | `home` band, `variant` `split` |
| `demo` | Book a demo | `name`: text (required); `email`: email (required, "Work email"); `company`: text (required); `team_size`: select `1-10`, `11-50`, `51-200`, `201-1000`, `1000+` (required); `goal`: textarea, at most 1000; `product_news`: yes/no checkbox; `ads_consent`: yes/no checkbox; `source`: hidden | saas-kit | `/demo` |
| `contact` | Contact | `name`: text (required); `email`: email (required); `topic`: select `Sales`, `Support`, `Partnerships`, `Press` (required); `message`: textarea (required), at most 2000 | saas-kit | `/contact` |

Form settings:

| Slug | Settings | Owner |
|---|---|---|
| `waitlist` | `submit_button_text` "Join the waitlist", `success_redirect_url` `/waitlist-thanks`, `confirmation_email` `false` (double opt-in is the email provider's) | saas-kit |
| `demo` | `submit_button_text` "Pick a time", `success_redirect_url` `/demo-schedule`, `notify_subject` "Demo request: {{company}}", `notify_reply_to` `email` | saas-kit |
| `contact` | `submit_button_text` "Send", `success_message` "Thanks, we will reply within one working day.", `notify_reply_to` `email` | saas-kit |

The `source` field is hidden with `{"source": "referrer"}`: the page that sent the visitor to `/demo`. It is never required.

Personal data. Every form keeps what it lists for 90 days with the visitor's IP off.

| Field | Why | Kept |
|---|---|---|
| `email` | to reply to the visitor (all three forms) and to add them to the waitlist | 90 days, IP off |
| `name` | to address the visitor in the reply (`demo`, `contact`) | 90 days, IP off |
| `company` | to prepare the demo for the right team | 90 days, IP off |
| `role` | to tailor the first message to the visitor's job | 90 days, IP off |
| `team_size` | to pick the right plan and demo | 90 days, IP off |
| `goal` | to prepare what to show in the demo | 90 days, IP off |
| `message` | to answer the question asked | 90 days, IP off |
| `source` | to know which page led to the demo request | 90 days, IP off |
| `product_news` | to record that the visitor asked for product email (`waitlist`, `demo`); the email provider keeps its own opt-in record | 90 days, IP off |
| `ads_consent` | to record that the visitor agreed to a hashed email going to ad platforms (`waitlist`, `demo`) | 90 days, IP off |

## 6. Pricing

The kit uses core's `pricing` section. Every key below is a core property name; the kit adds none.

| Key | Type | Owner | Notes |
|---|---|---|---|
| `heading` | string | core | section heading |
| `subheading` | string | core | |
| `variant` | `cards` or `table` | core | the kit uses `cards` |
| `periods` | array of 2 or 3 `{key, label, saving}` | core | the period switch; the first entry is selected on load (D3) |
| `key` | string | core | period key, inside `periods` |
| `label` | string | core | period label, inside `periods` |
| `saving` | string | core | optional note on a period, inside `periods` |
| `tiers` | array of tiers | core | |
| `name` | string | core | tier name |
| `description` | string | core | tier description |
| `price` | number | core | a tier without `price` shows "Custom"; inside `prices`, an absent `price` falls back to the tier `price`; an empty string shows a blank amount, not "Custom" |
| `currency` | string | core | a symbol |
| `billingPeriod` | string | core | label used when `periods` is absent |
| `prices` | array of `{period, price, note}` | core | one entry per period, inside a tier |
| `period` | string | core | a `periods[].key`, inside `prices` |
| `note` | string | core | small text under a price, inside `prices` |
| `features` | array of `{text, included, tooltip}` | core | tier feature list |
| `text` | string | core | feature text |
| `included` | boolean | core | feature ticked or not |
| `tooltip` | string | core | feature hint |
| `ctaText` | string | core | tier button label |
| `ctaLink` | string | core | tier button link |
| `isPopular` | boolean | core | highlights the tier |
| `badgeText` | string | core | badge on the tier |
| `matrix` | object `{heading, rows}` | core | plan comparison table |
| `rows` | array of `{feature, values, group}` | core | inside `matrix` |
| `feature` | string | core | row label, inside `rows` |
| `values` | array of strings | core | one entry per tier, inside `rows` |
| `group` | string | core | optional row group title, inside `rows` |

Kit data:

| Name | Value | Owner | Notes |
|---|---|---|---|
| period 1 | `month`, "Monthly" | saas-kit | selected on load |
| period 2 | `year`, "Yearly", saving "2 months free" | saas-kit | |
| plan names | Starter, Growth, Scale | saas-kit | the kit page shows names without `price` or `prices`, so every plan shows "Custom" and the period switch has nothing to switch; the seed holds the prices |
| `matrix.heading` | "Compare plans" | saas-kit | |
| `values` | one entry per tier: text, `yes` or `no` | saas-kit | |

## 7. Feed

| Name | Value | Owner | Notes |
|---|---|---|---|
| `settings.feed` | `true` on `update` | saas-kit | needs `archive_path` |
| RSS | `/changelog/feed.xml` | core | |
| Atom | `/changelog/atom.xml` | core | |
| feed title | "<site name>: Changelogs" | core | core pluralises the type name | |
| alternate links | on the archive and on entries | core | core prints them |
| footer item | "Changelog RSS" `/changelog/feed.xml` | saas-kit | |

## 8. Pages

Eleven pages, in creation order. Forms are created before pages.

| Slug | Path | Blocks | Owner | Notes |
|---|---|---|---|---|
| `home` | `/` | `hero`, `contact_form`, `logo_strip`, `features`, `stats`, `testimonials`, `cta` | saas-kit | homepage; the `contact_form` band is `form_slug` `waitlist`, `variant` `split` |
| `pricing` | `/pricing` | `content`, `pricing`, `faq`, `cta` | saas-kit | plan names without prices; faq answers billing questions |
| `demo` | `/demo` | `content`, `contact_form` | saas-kit | `form_slug` `demo` |
| `demo-schedule` | `/demo-schedule` | `content`, `appointments` | saas-kit | `link` empty, so the plugin setting is used; content "Pick a time" and the fallback text "If the calendar does not show, we email you within one working day to find a time" |
| `waitlist-thanks` | `/waitlist-thanks` | `content` | saas-kit | links to `/changelog` |
| `contact` | `/contact` | `content`, `contact_form` | saas-kit | `form_slug` `contact` |
| `about` | `/about` | `content` | saas-kit | |
| `security` | `/security` | `content` | saas-kit | headings only, no claims |
| `terms` | `/terms` | `content` | saas-kit | |
| `privacy` | `/privacy` | `content` | saas-kit | |
| `docs` | `/docs` | `content` | saas-kit | says where the documentation lives; the owner replaces it with a redirect or deletes it before a docs kit |

All placeholder text says "Replace this text".

## 9. Menus

| Name | Items (label -> path) | Owner |
|---|---|---|
| `header` (6) | Product `/features`, Customers `/customers`, Pricing `/pricing`, Changelog `/changelog`, Docs `/docs`, Book a demo `/demo` | saas-kit |
| `footer` (11) | Features `/features`, Pricing `/pricing`, Changelog `/changelog`, Customers `/customers`, Blog `/blog`, Docs `/docs`, Security `/security`, Contact `/contact`, Terms `/terms`, Privacy `/privacy`, Changelog RSS `/changelog/feed.xml` | saas-kit |

Menu locations are `header` and `footer`. "Book a demo" is a plain item.

## 10. Theme

Theme settings (`settings_schema` keys). A URL is accepted only as `https?://...` or `/path`; empty hides the link.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `color_mode` | `light`, `dark`, `auto`, default `light` | new-saas-theme | |
| `density` | `comfortable`, `compact`, default `comfortable` | new-saas-theme | same values as other first-party themes |
| `app_signin_label` | default "Sign in" | new-saas-theme | |
| `app_signin_url` | URL, default empty | new-saas-theme | empty hides the link |
| `app_signup_label` | default "Start free" | new-saas-theme | |
| `app_signup_url` | URL, default empty | new-saas-theme | empty hides the link |
| `status_url` | URL, default empty | new-saas-theme | empty hides the footer "Status" link |
| `offer_currency` | ISO 4217 code, default empty | new-saas-theme | empty prints no `Offer` (section 11) |
| `app_category` | default `BusinessApplication` | new-saas-theme | JSON-LD `applicationCategory` |

Layouts: `home`, `archive-feature`, `single-feature`, `archive-customer`, `single-customer`, `archive-update`, `single-update`.

Menu locations: `header`, `footer`.

CSS hooks the theme styles (core and plugin class names, never renamed here):

| Name | Value | Owner | Notes |
|---|---|---|---|
| pricing periods | `hm-pricing--periods`, `hm-pricing__periods`, `hm-pricing__period-input`, `hm-pricing__period-input--1` to `--3`, `hm-pricing__period-label`, `hm-pricing__saving` | core | the period switch |
| pricing prices | `hm-pricing__price--p1` to `--p3`, `hm-pricing__note` | core | one price block per period |
| pricing matrix | `hm-pricing__matrix`, `hm-pricing__matrix-heading`, `hm-pricing__table`, `hm-pricing__group`, `hm-pricing__mark`, `hm-pricing__mark--yes`, `hm-pricing__mark--no` | core | |
| pricing tiers | `hm-pricing__tier--popular`, `hm-pricing__badge`, `hm-pricing__cta` | core | |
| contact form | `hm-contact-form--centered`, `hm-contact-form--split`, `hm-form__*` | core | the waitlist band is `split` |
| appointments | `appointments`, `appointments__inner`, `appointments__title`, `appointments__frame`, `appointments__fallback` | appointments plugin | |
| popups | `hm-popups-bar`, `hm-popups-*` | popups plugin | |

The theme never defines a `section-pricing` or `section-contact_form` copy unless it needs the JSON-LD in section 11; how it does that is the theme's choice. The theme shows the `kinds` values as New, Improved and Fixed (D2).

## 11. JSON-LD

| Name | Value | Owner | Notes |
|---|---|---|---|
| `Organization`, `WebSite`, `WebPage` | printed on pages | core | |
| `Article` | printed for `update` entries | core | from `schema_org_type` |
| `SoftwareApplication` | `name` = site name, `applicationCategory` from `app_category`, `operatingSystem` "Web" | new-saas-theme | one per page that prints it |
| `Offer` | one per visible tier with a numeric price | new-saas-theme | only when `offer_currency` is set; nothing from hidden or placeholder values |

## 12. Owner setup

1. Paste a booking link the appointments plugin accepts (its README lists the hosts) in the appointments settings.
2. Tick `site.scripts` for `appointments` (scheduler frame), `ads-conversions` (click id script after consent) and `popups` (the bar).
3. Add the CRM and email provider keys in `crm-sync`, `subscriber-sync` and `form-alerts`.
4. Set `app_signin_url`, `app_signup_url` and `status_url` in the theme settings.
5. Set `offer_currency` to print `Offer` data.
6. Replace the plan names, prices and matrix on `pricing` with your own.
7. Replace every "Replace this text" placeholder.
8. Decide `/docs`: redirect it or delete it before a docs kit is applied.

## 13. Names rule

Later releases add names; they never rename or remove one. Reserved, not used now: content types `integration` and `compare`, plugin `waitlist`.
