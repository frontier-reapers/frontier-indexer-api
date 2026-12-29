# AGENTS.md

## Public repository

This repository is public. Keep credentials, private endpoints, operator-specific paths, and raw live data out of files, commits, issues, PRs, and CI logs. Use synthetic fixtures and placeholders in examples. Follow [SECURITY.md](SECURITY.md) for sensitive reports and [CONTRIBUTING.md](CONTRIBUTING.md) for verification.

## What we know about the indexer

- This is the API repository, not the upstream Frontier Indexer. The Go scaffold does not connect to PostgreSQL or expose public database access. See [kill-data findings](docs/kill-data.md) before implementing kill queries.
- An authorized read-only role was verified against a live PostgreSQL 17 / TimescaleDB deployment on 2026-12-27. It could select from all 99 tables in the `indexer` schema and had no table-level write grants there. Treat this as a dated observation, not a guarantee about future permissions or schema.
- `indexer.watermarks` held 78 pipeline watermarks. All advanced together during the sample; the newest indexed checkpoint was about one second old. Watermark age is not verified lag against the network head.
- `entities`, `power_grids`, and `creation_layout_modules` held about 6.2k, 4.3k, and 123k rows respectively at sampling time. Power-draw and module power-spec changes dominated stored event history (about 12.3M and 10.7M rows by chunk statistics). These are historical totals, not event rates.

## Working with live data

Use the authorized read-only role only when live verification is needed. Use explicit read-only transactions, short statement and lock timeouts, and bounded indexed queries. Prefer TimescaleDB chunk estimates to scanning entire event hypertables for exploratory counts. Verify schema and plans rather than treating this snapshot as a contract.

- Keep filtering and sorting on native PostgreSQL keys (for example `tribeId`, `solarSystemId`, and allowlisted `sort`/`dir` columns). Enrich external display names (such as World API `tribeName`) only for the returned page rather than joining or filtering against external API names.
