# Frontier Indexer API

This public repository is the starting point for an API over data produced by the [Frontier Indexer](https://github.com/Algo-Net/Frontier-Indexer). It is not the indexer itself and does not provide public access to its database.

**Status:** A Go REST scaffold for Reapers Arsenal. `GET /v1/status` requires authentication by default; there is no kill route or public deployment yet. See the [live kill-data findings and proposed API](docs/kill-data.md).

## Run the scaffold

Set up Go with [Mise, Nix, or a manual install](CONTRIBUTING.md#development-environment), then run `go run ./cmd/frontier-indexer-api` with these environment variables:

| Variable | Meaning |
| --- | --- |
| `API_ADDR` | Listener; defaults to `127.0.0.1:8080`. |
| `AUTH_PROVIDER` | `jwt` (default), `introspection`, or `none`. `none` allows fully unauthenticated use; keep it isolated from the public network. |
| `API_AUDIENCE` | Exact HTTPS resource identifier for this API; required in protected modes. |
| `JWT_ISSUER`, `JWT_JWKS_URL` | Exact issuer and pinned HTTPS public key set URL; required in JWT mode. |
| `ARSENAL_INTROSPECTION_URL`, `ARSENAL_CLIENT_ID`, `ARSENAL_CLIENT_SECRET` | HTTPS endpoint and confidential service credentials; required in introspection mode only. |
| `API_CORS_ORIGINS` | Comma-separated frontend origins for direct browser access to the VPS. No cross-origin access by default. |

In protected modes, `GET /v1/status` (or `HEAD`) requires a Bearer access token with this API's audience and the `kills:read` scope. It does not check PostgreSQL or indexer freshness. The scaffold has no database connection.

See the [Arsenal authentication setup](docs/AUTH.md) for the issuer changes, direct browser access without Cloudflare or Arsenal proxying, and deployment checks.

## Contributing

Start with [CONTRIBUTING.md](CONTRIBUTING.md) for checks and pull requests. See [AGENTS.md](AGENTS.md) for the initial indexer findings and guidance on working with live data.

- [Security policy and private vulnerability reporting](SECURITY.md)
- [Code of conduct](CODE_OF_CONDUCT.md)
- [Accessibility practices](ACCESSIBILITY.md)

## License

[MIT](LICENSE).
