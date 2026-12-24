# Members courses contract

Canonical names for the course additions to the `members` plugin, for the site type, the theme and the kit that build against them. Names only: no course code exists yet. Later releases may append; never rename or renumber.

The phase column names the members release part that ships each item: `members-courses` (courses, enrolment, gating), `members-learn` (lessons, progress), `members-paid` (offers, Stripe), `members-finish` (certificates, overview, keep rules). "members today" is the exact name already in `plugins/members` (reused as is); `—` marks a new name. Every new name was checked absent from `plugins/members` (see section 22).

Nothing in this folder is packaged: `scripts/build-plugin.sh` copies only `migrations ui assets partials sections schemas widgets` from the plugin root, so `courses/` never ships in the `.hmp`.

## 1. Plugin

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| name | `members` | all | `members` | no new plugin; courses extend members |
| `sdk` | `^0.33` | all | `^0.33` | course phases need nothing above it (`page_path_prefixes` needs 0.27, `entities.filter` 0.23) |
| version | `0.1.7` | all | `0.1.6` | patch release, never 0.2.0 (the publisher kit pins `members ^0.1`); see section 21 |
| description | "Members, paid tiers, courses and newsletters: email sign-in, Stripe subscriptions and course sales, gated posts and lessons, certificates, import, dashboard." | members-courses | — | 157 characters, no `"` `\` `\|` `&`; today's text lacks courses |
| UI title | `Members` | all | `Members` | unchanged |

## 2. Switch

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `courses_enabled` | setting, enum `auto` \| `on` \| `off`, default `auto` | members-courses | — | `auto` is on once the site has a published entry of type `course` (kept in `course_map` by the `entity.published` hook, with a one-time `entities.list` check while the map is empty); `on` and `off` are the owner's override |
| while off | behaviour | members-courses | — | every course path returns at once before any host call (`render.page` on `/courses/`, `/enrol`, `/certificate`); the `courses` builder source answers no items; course routes answer 404; the Courses tab is hidden; `access_options` lists no course items; `accessCheck` behaves exactly as 0.1.6 |

A kit cannot set a plugin setting (`plugins[]` carries only `name`, `range`, `grant`), so the site type turns courses on through its upfront question "Courses on".

## 3. Permissions

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`, `builder.data`, `log` | permissions | — | all nine held | no change |
| `entities.filter` | permission | members-courses | — | only when the upfront question "Lesson lock" is "Automatic on save"; reason in README: "sets each lesson's access from its preview tick when it is saved". Newly asking for it makes the update ask every members site's owner to confirm (grants cleared); README and CHANGELOG say so |
| `allowed_hosts` | none new | — | `api.stripe.com` and the mail provider hosts | Stripe Checkout and refunds use the host already allowed |
| `request_headers` | none new | — | `stripe-signature` | |
| `cookies` | none new | — | `s`, `ref`, `sent` | the browser name of the session cookie is `hmp_members_s` |

## 4. Reused as is

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| session cookie | `s` | — | `s` | 30 days sliding, never a course concern |
| sign-in | `POST /signin` | — | `POST /signin` | token 15 minutes, hash only |
| verify | `GET /verify`, `POST /verify` | — | `GET /verify` | |
| sign-out | `POST /signout` | — | `POST /signout` | |
| export | `GET /export/me` | — | `GET /export/me` | course data joins it (members-finish) |
| Stripe webhook | `POST /hooks/stripe` | — | `POST /hooks/stripe` | header `stripe-signature`, table `stripe_events` |
| checkout | `POST /checkout` | — | `POST /checkout` | the subscription branch; the course branch is new (section 16) |
| settings | `stripe_secret_key`, `stripe_webhook_secret` | — | `stripe_secret_key` | write-only; no new write-only setting |
| Stripe test | `POST /admin/stripe/test` | — | `POST /admin/stripe/test` | |
| comp | `POST /admin/members/{id}/comp` | — | `POST /admin/members/{id}/comp` | |
| member list | `GET /admin/members.csv` | — | `GET /admin/members.csv` | course columns join it (members-finish) |
| member delete | `POST /admin/members/{id}/delete` | — | `POST /admin/members/{id}/delete` | the student's own deletion path; no new delete route |
| cron | `prune` 1h, `send` 1m, `snapshot` 1h | — | `prune` | |
| builder source | `access_options` | — | `access_options` | |
| sections | `members_signin`, `members_welcome`, `members_account`, `members_gate` | — | `members_gate` | the last two grow course cases (section 14) |
| tables | `members`, `sessions`, `events`, `consents`, `stripe_events`, `tiers` | — | `stripe_events` | |

## 5. Page paths

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `/subscribe`, `/signin`, `/welcome`, `/account` | page paths | — | `/signin` | 4 today |
| `/enrol` | page path | members-courses | — | the enrol page (free) and the order form (paid, members-paid) |
| `/certificate` | page path | members-finish | — | the printable certificate, `?c=<code>` |
| `page_path_prefixes` | `["/courses/"]` | members-courses | — | course and lesson pages, uncached and private. The archive `/courses` itself is not under the prefix and stays cached; catalogue prices come from the `courses` builder source. A site whose own URLs start with `/courses/` gets those pages uncached (README says so); the filter returns at once while `courses_enabled` is off |

`page_paths` count: 4 today + 2 new = 6 of 16.

## 6. `page_query`

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `from`, `join`, `sent`, `e`, `t`, `session_id`, `claim` | query keys | — | `session_id` | 7 today |
| `course` | query key | members-courses | — | course key on `/enrol` |
| `offer` | query key | members-paid | — | offer id on `/enrol` |
| `c` | query key | members-finish | — | certificate code on `/certificate` |
| `next` | query key | members-learn | — | the lesson to open after sign-in |

`page_query` count: 7 today + 4 new = 11 of 16.

## 7. Access rule

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| lesson access | `access: {level: "tiers", tiers: ["enrolled"]}` | members-courses | — | on every non-preview lesson; a preview lesson carries no access (public). Upfront question "Lesson lock" decides whether `entity.before_save` (schema `lesson` only) writes this from the `preview` field, or the editor picks "Enrolled students" in "Who can read this". Changesets and the seed skip `before_save`: the site-type seed writes the same `access` |
| tier slug | `enrolled` | members-courses | — | fixed; passes `tierSlugRe`; only meaningful on schema `lesson` |
| `accessCheck` case | when `c.Entity.SchemaSlug == "lesson"`, required level `tiers` and `tiers` contains `enrolled` | members-courses | `accessCheck` | session, then member; `entities.get {id}` gives `parent_id`; `course_map` gives the course; granted when an active row exists in `course_enrolments` (one indexed query on `(member_id, course_id)`). Otherwise `paidGrant` decides the other slugs in the list, so an owner tier listed beside `enrolled` still grants |
| other schemas | `enrolled` is an ordinary tier slug | — | — | an owner tier called `enrolled` keeps its meaning. `enrolled` on a lesson with no course parent means any active enrolment |
| `access_options` | "Students of this lesson's course" (`tiers: ["enrolled"]`) and one item per course (`tiers: ["course-<key>"]`) | members-courses | `access_options` | key fixed in `course_map` when the course is first seen and kept when its slug changes; must pass `tierSlugRe` (at most 40 characters). Members' own items stay first and unchanged; course items are cut first at the 48 cap |

**Lesson slugs are unique per site.** Core serves a `/courses/{parent}/{slug}` URL by looking the entry up by slug only, so a slug repeated under two courses serves only under the course of its oldest row (section 22, A2). Until that is fixed in core, every lesson slug is prefixed with its course slug: `<course-slug>-<lesson-slug>`, for example course `basics` and lesson `welcome` give slug `basics-welcome` at `/courses/basics/basics-welcome`. The URL pattern stays `/courses/{parent}/{slug}`. Where the rule is applied:

- the site-type seed and the kit pages write the prefixed slug;
- `entity.before_save` for schema `lesson`, when "Lesson lock" is "Automatic on save", checks and prefixes the slug. The draft carries no parent (`EntityDraft` has none), so it finds the course through `entities.get {id}` and `course_map`; on `create` there is no id yet, so the editor or the seed supplies the prefixed slug and the first `update` completes it;
- access never depends on the slug: the check uses the entry id and `parent_id`.

The rule is to be relaxed, not kept, once core looks the entry up by parent as well; the `<course-slug>-` prefix is then optional and existing prefixed slugs keep working.

## 8. Public routes

All under `/p/members<path>`, `public: true`.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| enrol | `POST /enrol` | members-courses | — | free enrol; the paid branch hands over to Checkout (members-paid) |
| complete | `POST /complete` | members-learn | — | Mark complete |
| withdraw | `POST /withdraw` | members-paid | — | withdrawal inside the 14 day period |
| name | `POST /account/name` | members-finish | — | the name printed on the certificate |

## 9. Admin

A Courses tab in the members `ui` (roles owner and editor, as members today), hidden while `courses_enabled` is off. Sub-views: Overview, Courses, Students, Orders. Owner and editor: Overview, Courses (read, open or close), Students (progress, enrol by hand, revoke). Owner only: offers and prices, refunds, settings.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `GET /admin/courses` | route | members-courses | — | |
| `POST /admin/courses/{id}` | route | members-courses | — | open or close |
| `GET /admin/courses/students` | route | members-courses | — | |
| `POST /admin/courses/enrol` | route | members-courses | — | enrol by hand |
| `POST /admin/courses/enrolments/{id}/revoke` | route | members-courses | — | |
| `GET /admin/courses/offers`, `POST /admin/courses/offers` | routes | members-paid | — | owner only |
| `POST /admin/courses/offers/{id}/sync` | route | members-paid | — | Stripe product and price |
| `GET /admin/courses/orders` | route | members-paid | — | |
| `POST /admin/courses/orders/{id}/refund` | route | members-paid | — | owner only |
| `GET /admin/courses/overview` | route | members-finish | — | |
| admin script | `ui/courses.js`, `ui/courses_test.js` | members-courses | — | beside `ui/tiers.js` |

## 10. Settings

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `courses_enabled` | enum `auto`, default `auto` | members-courses | — | section 2 |
| `eu_waiver` | boolean, default true | members-paid | — | the waiver tick on the order form |
| `stripe_tax` | boolean, default false | members-paid | — | `automatic_tax` on Checkout |
| `order_retention_years` | integer 1-10, default 7 | members-finish | — | |
| `certificate_rule` | enum per upfront question "Cert rule" | members-finish | — | |
| `certificate_issuer` | text, default the site name | members-finish | — | |

Currency is per offer (`course_offers.currency`, as `tiers.currency`). Sessions and tokens keep members' constants. The withdrawal period is 14 days, fixed.

## 11. Migrations and tables

Append only; one file per phase so `-learn` and `-paid` never collide. Numbers follow the highest file on main today (`007_send_checks.sql`); they are re-checked when the part takes the `plugins/members` lock.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `008_courses.sql` | file | members-courses | — | `course_map` (entity id, key, slug, title, open); `course_enrolments` (member_id FK cascade, course_id, source `comp` \| `free` \| `order`, order id, starts_at, ends_at, revoked_at; index `(member_id, course_id)`); widens the `events.kind` CHECK with `enrol` |
| `009_course_learn.sql` | file | members-learn | — | `course_progress` (member_id, lesson entity id, course_id, completed_at; unique `(member_id, lesson)`); `events.kind` + `complete` |
| `010_course_paid.sql` | file | members-paid | — | `course_offers` (kind `course` \| `bundle`, courses, amount, currency, Stripe product and price ids, open); `course_orders` (member_id nullable, Stripe session and payment intent ids, amount, currency, tax, status, waiver_at, withdrawn_at, refunded_at); `events.kind` + `withdraw`, `refund`; `consents.how` + `enrol` |
| `011_course_finish.sql` | file | members-finish | — | `course_certificates` (code unique, member_id, course_id, name as issued, issued_at); `events.kind` + `certificate` |

`-learn` and `-paid` take 009 and 010 in this order whichever merges first. Every new table starts with `course_`. `stripe_events` is reused for idempotency.

## 12. Cron

None new. `prune` (finish) gets keep rules: never delete a member with a live enrolment, an order inside `order_retention_years`, or a certificate; an order is unlinked (member_id null, email gone) when its member is deleted.

## 13. Hooks

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `access.check` | grows the `enrolled` case | members-courses | `access.check` | section 7 |
| `render.page` | grows course cases | members-courses | `render.page` | appends blocks on `/courses/` paths and fills `/enrol`, `/certificate` |
| `builder.data` | grows the `courses` source | members-courses | `builder.data` | |
| `entity.before_save` | schema `lesson` only | members-courses | — | only with "Lesson lock" automatic; writes `access` from `preview` and applies the slug prefix (section 7); never refuses a save, on error leaves the draft and logs |
| `entity.published`, `entity.updated`, `entity.deleted` | keep `course_map` in step for schema `course` | members-courses | `entity.published` | members already handles these for newsletters; course code returns at once for other schemas |
| `jsonld.enrich` | course pages | members-finish | — | |

## 14. Sections

Parameters are the `content` keys listed; skeletons are in the Markup appendix.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `members_course_outline` | modules and lessons list | members-courses | — | `state`, `course`, `modules` |
| `members_course_enrol` | price card | members-courses | — | `state`, `course`, `price`, `lessons` |
| `members_course_player` | outline rail, prev/next, Mark complete | members-learn | — | `state`, `course`, `lesson`, `modules`, `prev`, `next` |
| `members_course_catalogue` | course list | members-courses | — | `items` from the `courses` source |
| `members_course_enrol_form` | the `/enrol` page | members-courses | — | `state`, `course`, `offer`, `waiver` |
| `members_certificate` | the certificate | members-finish | — | `name`, `course`, `issuer`, `issued_at`, `code` |
| `members_gate` | gains an `enrolled` branch | members-courses | `members_gate` | "This lesson is part of <course>", lessons count, price or Free, Enrol now, sign in |
| `members_account` | gains a My courses block | members-learn | `members_account` | `state` member plus a `courses` list; themes that override `members_account` do not show it (README) |

Kit pages carry `content` plus one `members_*` block. On course and lesson pages the plugin appends its blocks with `render.page`; a block of type `members_course_outline` or `members_course_enrol` already in the page marks where it goes, otherwise they go after the body. Course pages stay section-built.

## 15. Builder sources

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `courses` | source, kind `items`, param `course` | members-courses | — | items: title, url, cover, level, length, price text, "Free", lessons count |
| `access_options` | source | — | `access_options` | grows the course items (section 7) |

## 16. Stripe

A course branch beside the subscription one.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| Checkout mode | `payment` | members-paid | — | `allow_promotion_codes`; `automatic_tax` when `stripe_tax` |
| metadata `hm_course_order` | order id | members-paid | — | |
| metadata `hm_course_offer` | offer id | members-paid | — | members uses `hm_tier`, `hm_interval` |
| webhook events | `checkout.session.completed`, `checkout.session.expired` (mode `payment`, with `hm_course_order`), `charge.refunded` | members-paid | `POST /hooks/stripe` | idempotent by event id in `stripe_events`; a refund before the completion event never grants |
| `Idempotency-Key` | `hm-course-<kind>-<id>` | members-paid | `Idempotency-Key` | outgoing calls |
| return | `/welcome?session_id=` | members-paid | `session_id` | learns the payment branch: a new payer is signed in at once; an existing address gets a claim-style link, members' rule |

## 17. Mail kinds

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `course_welcome_free` | mail kind | members-courses | — | |
| `course_receipt` | mail kind | members-paid | — | waiver record or withdrawal deadline |
| `course_withdrawal_ack` | mail kind | members-paid | — | |
| `course_refund` | mail kind | members-paid | — | |
| `course_completion` | mail kind | members-finish | — | certificate link |

Sign-in mails are members' own. Event kinds added to `events.kind`: `enrol`, `complete`, `certificate`, `withdraw`, `refund`.

## 18. CSS hooks

The theme styles only these; skeletons are in the Markup appendix. Members uses `.hm-mb` and `.hm-members-gate`; course hooks use `.hm-crs`.

`.hm-crs`, `.hm-crs-outline`, `.hm-crs-outline__module`, `.hm-crs-outline__item` (modifiers `--done`, `--current`, `--locked`, `--preview`), `.hm-crs-player`, `.hm-crs-player__nav`, `.hm-crs-complete`, `.hm-crs-gate` (inside `.hm-members-gate`), `.hm-crs-price`, `.hm-crs-price__amount`, `.hm-crs-enrol`, `.hm-crs-steps`, `.hm-crs-waiver`, `.hm-crs-account`, `.hm-crs-progress`, `.hm-crs-continue`, `.hm-crs-certificate` (with print rules), `.hm-crs-notice`.

## 19. Schemas

Two content types, copied byte for byte by the kit and the site type from `schemas/course.json` and `schemas/lesson.json`; the appendices below equal those files.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `course` | `/courses/{slug}`, archive `/courses`, `schema_org_type` `Course`, `author_from` `instructor` | members-courses | — | `instructor` is the slug of a core `person` entry (core has no entry-reference field kind) |
| `lesson` | `/courses/{parent}/{slug}`, `editor` `post` | members-courses | — | core refuses `editor: post` without a string property `content`, so `lesson` declares it. Comments are left unset: the upfront question "Discussion" decides. The parent is a `course` entry (cross-type parent). The slug follows section 7 |

## 20. Renamed

None. Members names are not renamed; later releases append and never renumber.

## 21. Version

| Name | Value | Notes |
|---|---|---|
| members version | `0.1.7` | next after the maximum of the last tag and the version on main |
| last tag | `members/v0.1.5` | `git ls-remote --tags origin 'members/v*'` |
| main today | `0.1.6` | `git show origin/main:plugins/members/plugin.json \| jq -r .version`; not yet tagged |
| migrations | `008` to `011` | `git ls-tree --name-only origin/main plugins/members/migrations/` ends at `007_send_checks.sql` |

Re-check all four at lock time: if `0.1.6` is never released alone, the phases may take it.

## 22. Checks

Run on a fresh local site: core built from source at tag `backend/v1.5.10` plus 240 commits (`703fa29cb`), members `0.1.6` from main loaded as a development copy (a scratch copy with a probe added to `render.page` and `access.check`; nothing patched in members or core). The two content types were applied from `schemas/*.json`.

| Check | Result | Behaviour |
|---|---|---|
| A2 cross-type child URL and order | BLOCKED (core gap) | A lesson with `parent_id` set to a `course` entry is created (201) and served at `/courses/<course>/<lesson>` (200); two lessons with the same slug under two courses are both created. But only the one under the course of the oldest row serves: `/courses/<second-course>/<shared-slug>` is 404. `resolveEntity` (`backend/internal/server/public_resolve.go`) loads the entry by slug only for a `{parent}` pattern through `GetPublishedBySlugAndSchemas` (`backend/internal/entity/public_repository.go`, `ORDER BY locale, created_at, id LIMIT 1`) and then rejects it when that one row's parent differs; the second row is never a candidate. Unique lesson slugs serve fine. Reorder passes: moving a lesson (`position`, the call behind the admin Reorder page) renumbers only the siblings of the same parent, 1-based. Consequence: the binding slug rule in section 7 |
| A3 plugin blocks on a gated post-editor entry | PASS | With `page_path_prefixes: ["/courses/"]` a block appended by `render.page` is in the HTML of a gated lesson for a visitor with no session, with another cookie (teaser only) and with a granted session (teaser and body) |
| A4 `access.check` finds the course | PASS | In `access.check` the entry is `schema_slug=lesson` and `entities.get {id}` returns `parent_id` of the course |

Core files of the A2 gap: `backend/internal/server/public_resolve.go` (`resolveEntity`) and `backend/internal/entity/public_repository.go` (`GetPublishedBySlugAndSchemas`). Observation: the gate section is not drawn on a site with no plan or tier (core needs at least one plan in the gate answer), so the `enrolled` gate branch is checked when built.
