# Frontier Indexer API

This public repository is the starting point for an API over data produced by the [Frontier Indexer](https://github.com/Algo-Net/Frontier-Indexer). It is not the indexer itself and does not provide public access to its database.

**Status:** A Go REST API for Reapers Arsenal with character directory, assembly directory, tribe list, kill feed, and counts by solar system. Data access is protected by default. See the [kill-data findings](docs/kill-data.md), [schema ERD](docs/schema-erd.md), and the [OpenAPI contract](cmd/frontier-indexer-api/openapi.json).

## Run the API

Set up Go with [Mise, Nix, or a manual install](CONTRIBUTING.md#development-environment), then run `go run ./cmd/frontier-indexer-api` with these environment variables:

| Variable | Meaning |
| --- | --- |
| `API_ADDR` | Listener; defaults to `127.0.0.1:8080`. |
| `AUTH_PROVIDER` | `jwt` (default), `introspection`, or `none`. `none` allows fully unauthenticated use; keep it isolated from the public network. |
| `API_AUDIENCE` | Exact HTTPS resource identifier for this API; required in protected modes. |
| `JWT_ISSUER`, `JWT_JWKS_URL` | Exact issuer and pinned HTTPS public key set URL; required in JWT mode. |
| `ARSENAL_INTROSPECTION_URL`, `ARSENAL_CLIENT_ID`, `ARSENAL_CLIENT_SECRET` | HTTPS endpoint and confidential service credentials; required in introspection mode only. |
| `API_CORS_ORIGINS` | Comma-separated frontend origins for direct browser access to the VPS. No cross-origin access by default. |
| `INDEXER_DATABASE_URL` | PostgreSQL connection URL for a dedicated read-only role. Inject credentials from the service's secret store and connect on the VPS internal network. |
| `INDEXER_TENANTS` | Comma-separated tenant slugs to allow on data routes, e.g. `stillness`. A token with `indexer:read` can read every enabled tenant. |
| `WORLD_API_BASE_URL` | Optional HTTPS World API v2 base URL for `/tribes/{id}` name enrichment; defaults to `https://world-api-stillness.live.pub.evefrontier.com/v2`. |

Set both database variables to enable data reads. With both unset, the app runs in docs/status-only mode and data routes return `503` after authentication. In protected modes, `GET /indexer/v1/status` (or `HEAD`) and data requests require a Bearer access token with this API's audience and the `indexer:read` scope. Status does not check PostgreSQL or indexer freshness.

Set `KILL_CACHE_SOCKET` to an absolute path to a private Valkey Unix socket to enable optional caching of `/kills/by-solarsystem` (15-minute TTL) and optional L2 caching of World API tribe name resolution (30-minute positive / 15-minute 404 TTL alongside the in-memory L1 cache). Omitted time bounds on `/kills/by-solarsystem` share the window computed on the first cache miss; the response reports that window's actual `from` and `to`. Explicit bounds retain their exact meaning. Cache failures fall back to PostgreSQL or direct World API lookups, and HTTP responses still use `Cache-Control: no-store`.

Open `/indexer/docs` on the running API for public Scalar docs, or fetch `/indexer/openapi.json`. The five data routes use `/indexer/v1/{tenant}` followed by `/characters`, `/assemblies`, `/tribes`, `/kills`, or `/kills/by-solarsystem`. Filtering and sorting operate on native PostgreSQL keys (`tribeId`, `solarSystemId`, `ownerId`, `killerId`, `victimId`, `online`, and `sort`/`dir`), and list routes support both cursor and numbered `page` pagination with a `total` count.

See the [Arsenal authentication setup](docs/AUTH.md) for the issuer changes, direct browser access without Cloudflare or Arsenal proxying, and deployment checks.

## Contributing

Start with [CONTRIBUTING.md](CONTRIBUTING.md) for checks and pull requests. See [AGENTS.md](AGENTS.md) for the initial indexer findings and guidance on working with live data.

- [Security policy and private vulnerability reporting](SECURITY.md)
- [Code of conduct](CODE_OF_CONDUCT.md)
- [Accessibility practices](ACCESSIBILITY.md)

## License

[MIT](LICENSE).
