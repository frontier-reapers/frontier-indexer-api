# Kill data: live findings and REST proposal

This is a proposal, not an implemented endpoint or a promise of schema stability. It targets the Reapers Arsenal kill feed, not arbitrary indexer queries.

## What the indexer holds

On 2026-12-27 at 19:34 UTC, read-only catalog queries and an existence probe against PostgreSQL 17.12 / TimescaleDB found:

| Observation | Result |
| --- | --- |
| Kill source | `indexer.killmails` contains rows. A parent planner estimate of zero was **not** a row count. |
| Storage | Hypertable on `occurred_at`, seven-day chunks; three chunks at inspection, none compressed. |
| Columns | `id`, `version`, `kill_id`, `tenant`, `occurred_at`, `solar_system_id`, `loss_type`, `killer_id`, `victim_id`, `reporter_id`; all non-null. |
| Indexes | Unique `(id, occurred_at)` and descending `occurred_at`. No observed indexes led with `tenant`, `kill_id`, `killer_id`, or `victim_id`. |
| Recent feed plan | `EXPLAIN` for the first 51 rows in seven days, sorted by `(occurred_at DESC, id DESC)`, showed Timescale `ChunkAppend`, time index scans and incremental sort. This was a plan, not a timing measurement or a tenant-filtered benchmark. |
| Possible enrichment | `indexer.character_identities` has a unique `entity_id` and holds names and tribe IDs. Whether a join is correct across tenants and how often it matches were not verified. Current names would not necessarily be names at kill time. |

The [upstream migration][migration], [model][model], and [handler][handler] in the source snapshot distinguish the Sui object ID (`id`) from the tenant's killmail ID (`kill_id`, stored as a decimal string). The participant and system fields are flattened entity IDs; the richer entity keys are not stored in this row. `occurred_at` comes from the kill timestamp. The model distinguishes `SHIP` and `STRUCTURE`, and the handler records created killmail objects and deduplicates by the primary key. Neither the live row schema nor the handler supplies damage, assists, lost ship type or items, precise coordinates, or a transaction digest. Don't infer these from unrelated inventory or entity state.

The inspection did not count all kills, establish feed completeness, or measure lag against the network head. Sources are the dated live checks above (`information_schema.columns`, `pg_indexes`, `timescaledb_information.chunks` and `dimensions`, `EXISTS`, `EXPLAIN`) and the upstream snapshot. No sample records are published here.

## Proposed first release

**`GET /v1/kills`** is the only kill route needed for the first front-end view. Require a Bearer access token with an audience explicitly for this API and a proposed `kills:read` scope. Before deployment, agree with Arsenal whether that scope grants the configured tenant's feed to every holder, or whether per-user entitlements are required. For the first release, configure one tenant server-side and never let a request select another tenant.

- Query: `limit` defaults to 50, allowed range 1–100. Optional `from` (inclusive) and `before` (exclusive) are RFC 3339 times. Default to the last seven days; reject windows wider than seven days initially. Clients can request earlier seven-day windows. Use an opaque `cursor` for the next page; keep the original time window fixed and reject malformed cursors or cursors for a different query or tenant.
- Response: JSON `{"items":[...],"nextCursor":null}`. Use UTC RFC 3339 times and strings for chain and decimal IDs to avoid JavaScript integer precision loss. A list item contains `id` (Sui object ID), `killId`, `occurredAt`, `solarSystemId`, `lossType`, `killerId`, and `victimId`. Don't expose the reporter, version, wallet addresses, or internal tenant selector without a UI requirement. Return `200` with `items: []` for an empty window.
- Read path: parameterized query with a tenant predicate, a bounded time window, stable `(occurred_at, id)` ordering, a tuple comparison for subsequent pages, and `LIMIT limit+1`. Budget the cursor tie-breaker and tenant filter on representative chunks before shipping. Don't compute an unbounded total. If measured plans require an index, discuss it with the operator rather than changing upstream storage from this API.
- Errors: `400` for invalid query parameters, `401` for absent or invalid credentials, `403` for insufficient scope, and `503` if a required dependency is unavailable. Use `Cache-Control: no-store` initially and no token in URLs. The browser calls the VPS API directly; configure allowed origins and token validation as described in [authentication setup](AUTH.md). Only CORS preflights are anonymous in the protected modes.

Defer detail (`GET /v1/kills/{id}`), player or system filtering, and name enrichment until the UI needs them. Before adding detail, verify object ID uniqueness across the dataset or keep the timestamp in a record identifier; the database enforces only the pair. Before adding filters, verify access paths and the tenant model. No PostgreSQL connection or kill route is included in the scaffold.

[migration]: https://github.com/Algo-Net/Frontier-Indexer/blob/47891065a7bcdc99c5dc262d31bfcee67a8de7c5/migrations/2026-12-15-000078-0000_killmails/up.sql
[model]: https://github.com/Algo-Net/Frontier-Indexer/blob/47891065a7bcdc99c5dc262d31bfcee67a8de7c5/src/models/world/killmail/killmails.rs
[handler]: https://github.com/Algo-Net/Frontier-Indexer/blob/47891065a7bcdc99c5dc262d31bfcee67a8de7c5/src/handlers/world/killmail/killmail_handler.rs
