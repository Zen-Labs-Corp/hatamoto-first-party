# fixtures

Seasons, competitions, fixtures, results and league tables for any two-sided game, with result links for team managers, calendar feeds and a round-robin generator.

Status: not released. This folder holds the shared names (CONTRACT.md), the `match` content type (schemas/match.json) and a stub manifest; the plugin itself arrives in later releases.

## Permissions

- `settings`: reads its own settings (stub only).
- `entities.write.own`: required by the `match` content type (stub only).

## Build

From the repository root: `scripts/build-plugin.sh plugins/fixtures`.

## License

Apache-2.0.
