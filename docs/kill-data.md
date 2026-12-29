# Kill data: live findings and API mapping

The API exposes the Indexer data Reapers Arsenal needs, not the full database. The [OpenAPI contract](../cmd/frontier-indexer-api/openapi.json) defines requests and responses and is served with Scalar at `/indexer/docs`.

## What the indexer holds

Dated, read-only checks on 2026-12-27 against PostgreSQL 17.12 / TimescaleDB found:

| Observation | Result |
| --- | --- |
| Kill source | `indexer.killmails` contains rows. A parent table planner estimate of zero was **not** a row count. |
| Storage | Hypertable on `occurred_at`, with seven-day chunks; three chunks at inspection, none compressed. |
| Columns | `id`, `version`, `kill_id`, `tenant`, `occurred_at`, `solar_system_id`, `loss_type`, `killer_id`, `victim_id`, `reporter_id`; all non-null. |
| Indexes | Unique `(id, occurred_at)` and descending `occurred_at`. No observed indexes led with `tenant`, `kill_id`, `killer_id`, or `victim_id`. |
| Query plans | The recent feed used time index scans with `ChunkAppend`. The 31-day summary plan scanned selected chunks and deduplicated before grouping. The character directory plan joined current-state tables and sorted by item ID and object ID. These are plans, not latency benchmarks. |
| Character names | The killmail participant ID is `entities.item_id`, looked up with the killmail tenant. `character_identities.entity_id` identifies characters by the Sui entity object ID (`entities.id`), but its `name` was the literal `identity` in the sample. The display name is `entity_metadata.name`, joined on that object ID. On one UTC-day sample, 23 of 25 distinct participant IDs had display names; two did not resolve to an entity. |

The [upstream migration][migration], [model][model], and [handler][handler] distinguish the Sui object ID (`id`) from the tenant's killmail ID (`kill_id`, stored as a decimal string). Participant and solar-system IDs are flattened entity IDs. The loss type is `SHIP` or `STRUCTURE`. The killmail does not provide damage, assists, lost ship type or items, precise coordinates, or a transaction digest. None of these checks established feed completeness or lag against the network head.

## How the API maps the data

- The character directory returns tenant-scoped character IDs, current metadata names where available, tribe IDs (enriched with cached World API names), Sui owner addresses, assembly counts (non-character entities owned via `access_caps`), distinct kill counts (where `killer_id` matches the character's item ID), and aggregated `eve_coins` balances (with `eve_currency` metadata) when indexed. The assembly directory returns non-character entities linked through `access_caps` to their owning character (when applicable), cached owner tribe names, and `power_grids` settlement state. The kill feed returns the Sui record ID and the tenant kill ID. Participant names may be `null`; clients can display the ID instead. These are current indexed names, not names as of the kill timestamp.
- List routes (`/characters`, `/assemblies`, and `/kills`) support both keyset cursor pagination (`cursor`) and numbered pagination (`page`, mutually exclusive with `cursor`) and return a `total` count for the filtered query. Characters filter by `q` (literal name or Sui address substring, or exact character ID) and `tribeId`, and sort by `id`, `name`, `tribeId`, `suiAddress`, `assemblyCount`, `killCount`, or `eveBalance`. Assemblies filter by `q` (name, object ID, or exact item ID), `ownerId`, `owner`, `tribeId`, and `online`, and sort by `id`, `name`, `ownerId`, `tribeId`, `online`, or `lastSettledAt`. The kill feed filters by `solarSystemId`, `killerId`, `victimId`, `killer`, `victim`, `from`, and `to`, and defaults to newest first (`occurredAt desc`). Filters are applied before pagination, and cursors are bound to the tenant, route, sort, and active filters.
- The solar-system endpoint takes a bounded time window and counts each tenant kill ID once in that window, using its most recent matching record to assign the system if duplicates exist. Solar-system identifiers are strings and can be resolved against Arsenal's system data.

No migrations or Indexer indexes are installed by this API. Its PostgreSQL pool uses read-only transactions, database timeouts, and bounded queries. Verify performance against representative data before changing indexes or widening the summary window.

[migration]: https://github.com/Algo-Net/Frontier-Indexer/blob/47891065a7bcdc99c5dc262d31bfcee67a8de7c5/migrations/2026-12-15-000078-0000_killmails/up.sql
[model]: https://github.com/Algo-Net/Frontier-Indexer/blob/47891065a7bcdc99c5dc262d31bfcee67a8de7c5/src/models/world/killmail/killmails.rs
[handler]: https://github.com/Algo-Net/Frontier-Indexer/blob/47891065a7bcdc99c5dc262d31bfcee67a8de7c5/src/handlers/world/killmail/killmail_handler.rs
