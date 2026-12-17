# Changelog

## 0.1.0

First release: listings, form-alerts, subscriber-sync and share-buttons, the hinata theme, the Job and
Company content types, the Job application, Report a job and Contact forms, 16 pages and a header and
a footer menu. Needs a Hatamoto with the `kit.forms` and `plugin.page-sections` features (`sdk ^0.33`)
and `listings` 0.14.0 or later. The `listings` and `hinata` minimums are raised to the releases that
ship the job board parts before this kit is published.

The jobs search filters use what `listings` 0.14.x supports: the salary filter is "at least" on the
minimum salary. The "Posted" filter, the salary range match and the multi-value remote regions
filter (`range_at_least`, `within_days` and `multi`) come with the later `listings` release, and the
kit then switches to them.
