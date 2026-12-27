# Contributing

- **Sign off every commit** (`git commit -s`): the Developer Certificate of
  Origin, checked on every pull request by the `dco` workflow.
- **One plugin per folder.** `plugins/<name>/` holds one Go module; the folder
  name, `plugin.json` `"name"` and the route prefix `/p/<name>/` are the same.
- **One kit per `kits/<name>/`**; the folder is the `kit.json` name. A kit holds
  only `kit.json`, `README.md`, `LICENSE` and `CHANGELOG.md`.
- **A new plugin** starts from `scripts/new-plugin.sh <name> "<description>"`.
- **Before a pull request**, run `scripts/build-plugin.sh plugins/<name>` for
  every plugin you touched. CI runs the same script.
- **Before a pull request that touches a kit** or a plugin a kit names, run
  `scripts/check-kit.sh kits/<name>`. A kit's schema must equal the plugin's
  `schemas/<slug>.json` (a plugin with `entity_schema`) and every `kit-schemas/<slug>.json` (a type the kit owns; not packed with the plugin), and it has one page per plugin page path. A block type that comes from the kit's
  theme must be listed in `scripts/kit-theme-sections.txt`. A plugin whose page replaces a
  `props.anchor` block must be listed in `scripts/kit-anchor-plugins.txt`.
  A plugin page path a kit may leave out is listed as `<plugin> <path>` in `scripts/kit-optional-paths.txt`.
  A plugin section that renders without `render.page` is listed in `scripts/kit-free-sections.txt`;
  a listed section of a kit plugin passes before the plugin ships it, with a note. With
  `CHECK_KIT_STRICT=1` (which `scripts/build-kit.sh` sets) it fails instead: a packed kit never ships
  a block whose section does not exist.
  A plugin section declared in the plugin's CONTRACT.md but not built yet is listed in
  `scripts/kit-planned-sections.txt`: it passes the same way, and strict fails it, but it still needs
  the plugin's `render.page`.
- **Keep permissions minimal.** A new permission in `plugin.json` needs a
  reason in the pull request.
- **Migrations** (`migrations/*.sql`) are append-only once released.
- **No `go.work`**, no `replace` of `hatamoto.dev/sdk`, no local-path
  `replace`: the registry build refuses them.
- The `sdk` range in `plugin.json` must match the `hatamoto.dev/sdk` version in
  `go.mod`.

Security reports: see the core repository's
[SECURITY.md](https://github.com/Zen-Labs-Corp/hatamoto/blob/main/SECURITY.md),
not a public issue.
