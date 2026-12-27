# Connect Reapers Arsenal to the Frontier Indexer API

The browser obtains an access token from Reapers Arsenal, then **calls the Frontier Indexer API on the VPS directly**. Cloudflare and the Arsenal API do not proxy those requests. Arsenal is the token issuer, not the data gateway. The browser never receives a service client secret.

## Choose a provider

| `AUTH_PROVIDER` | What the API accepts |
| --- | --- |
| `jwt` (default when unset or empty) | Signed access tokens, validated against a configured issuer and pinned HTTPS JWKS URL. Missing JWT configuration or a failed initial key fetch stops startup. |
| `introspection` | Opaque access tokens, checked server-to-server with Arsenal on every request. The browser still calls the VPS directly. |
| `none` | No authentication at all, including for clients outside a browser. Use only on an isolated development instance. Do not deploy this mode to a public listener. |

An unrecognized provider is a startup error. Neither protected mode falls back to `none`. The scaffold has been tested with local TLS fixtures, not a live issuer. As currently implemented, Arsenal does not issue access tokens for the Indexer resource or provide the introspection endpoint in this guide.

## Configure direct browser access

1. Give the VPS endpoint its own HTTPS URL, for example `https://indexer.example.invalid`. Point DNS directly at the VPS (DNS-only if managed through Cloudflare). Terminate TLS on the VPS and forward locally to the Go listener, `127.0.0.1:8080` by default. Forward `Authorization` and `Origin` without logging credentials. Apply request-rate and concurrency limits at the VPS ingress. Do not expose PostgreSQL or the Go listener publicly in plaintext.
2. Set `API_CORS_ORIGINS=https://arsenal.example.invalid` on the Go service. This is the **origin hosting the frontend**, not the API URL, unless they happen to be the same. Separate exact origins with commas; include a nondefault port, if used, but no path or trailing slash. Wildcards are not accepted. HTTPS is required except for explicit HTTP loopback origins for development. Leave it unset to disable cross-origin browser access.
3. From the frontend, send the access token explicitly in the `Authorization` header. Do not send it in a URL or rely on session cookies crossing origins.

```js
const response = await fetch("https://indexer.example.invalid/indexer/v1/status", {
  headers: { Authorization: `Bearer ${indexerAccessToken}` },
  credentials: "omit",
});
```

For an allowed origin, the API handles the browser's unauthenticated `OPTIONS` preflight for `GET` or `HEAD` with `Authorization`. It returns no data. The subsequent request still needs a valid token in either protected mode. A disallowed origin gets no CORS permission. CORS is a browser rule, not access control for non-browser clients. Use a local TCP probe if you need liveness without a token. The Scalar page, its initialization script, and the OpenAPI document are public; trying an API request from Scalar still requires a token in protected modes. Scalar sends requests directly to the VPS, not through a third-party proxy.

## Configure Arsenal token issuance

- **Register a dedicated resource and scope.** For example, use the exact resource identifier `https://indexer.example.invalid/` and scope `indexer:read`. Set `API_AUDIENCE` to that identical string (including the example's trailing slash). `worker/oauth-resources.ts` currently recognizes only the member API and MCP; extend the resource and scope handling across authorization, token exchange, and refresh.
- **Grant the scope only to eligible users.** `indexer:read` grants access to the character directory, kill feed, and solar-system counts for every tenant enabled in `INDEXER_TENANTS`. The API does not implement per-user tenant entitlements. Enable only tenants that all holders of this scope may read.
- **Use authorization code with S256 PKCE for a browser OAuth client.** Request the Indexer [resource identifier][resource] and `indexer:read`; bind the resource to the grant, and preserve that binding on exchange and refresh. Reject a conflicting resource if supplied at exchange. Use the resulting **access token**, never the session cookie, refresh token, ID token, or an existing access token meant for a different API.

### JWT mode (default)

Example VPS configuration (all domains are placeholders):

```dotenv
AUTH_PROVIDER=jwt
API_AUDIENCE=https://indexer.example.invalid/
JWT_ISSUER=https://arsenal.example.invalid
JWT_JWKS_URL=https://arsenal.example.invalid/api/oauth/jwks
API_CORS_ORIGINS=https://arsenal.example.invalid
```

Arsenal must add issuance of signed access tokens and publish the corresponding **public** keys at the configured JWKS URL. Its current OIDC JWKS is for ID tokens and publishing it alone will not make Arsenal's opaque access tokens work. The API does not discover a JWKS endpoint from a token, follow redirects, or use a URL or embedded key in a token header to select a trust source.

- **JOSE header:** `alg: RS256`, `typ: at+jwt` (or `application/at+jwt`), and a nonempty `kid` identifying a key in the JWKS. Publish an RSA public signing key of at least 2048 bits. Use a distinct `kid` for each key and do not reuse IDs on rotation. See the [JWT access token profile][access-jwt].
- **Claims:** `iss` equals `JWT_ISSUER` exactly. `aud` is the `API_AUDIENCE` string or a list containing that exact value; issue Indexer tokens for this resource alone. `exp` is required and is Unix **seconds**. If provided, `nbf` and `iat` are checked against the API clock as well. `scope` is a space-delimited string containing the complete scope `indexer:read`.
- **Rotation and revocation:** The Go API fetches the JWKS at startup and refreshes it every minute. Prepublish a new key and allow a successful refresh before signing with it; retain the old key until its tokens expire unless it must be revoked. On refresh failure, the last successful key set stays in use; monitor refresh failures. JWTs are not checked against Arsenal's revocation records and can remain usable until expiry, so issue short-lived tokens. If you need per-token revocation on the next request, use introspection instead.

### Opaque-token introspection mode

Set `AUTH_PROVIDER=introspection`, `API_AUDIENCE` to the registered resource and `ARSENAL_INTROSPECTION_URL` to a dedicated HTTPS endpoint in Arsenal, for example `https://arsenal.example.invalid/api/oauth/introspect`. Register a separate confidential client allowed to inspect access tokens for the Indexer resource only. Set `ARSENAL_CLIENT_ID` and `ARSENAL_CLIENT_SECRET` on the Go service and store the secret in the issuer and VPS secret stores, not in frontend settings or source control.

The API sends an [RFC 7662 introspection][introspection] request with [client_secret_basic][basic] authentication:

```http
POST /api/oauth/introspect HTTP/1.1
Host: arsenal.example.invalid
Authorization: Basic <encoded service client credentials>
Content-Type: application/x-www-form-urlencoded
Accept: application/json

token=<form-encoded-access-token>&token_type_hint=access_token
```

Basic credentials are Base64 of the form-encoded client ID, a colon, then the form-encoded client secret. The endpoint must not redirect. The API has a two-second client timeout and a 16 KiB response-body limit for introspection. Do not log the Authorization header or body.

Arsenal can adapt its token-record validation in `worker/oauth-actor.ts` and `worker/oauth-token.ts`. Verify access token type, stored resource, expiry, revocation, grant/client state, and current user eligibility. The `token_type_hint` is not proof of token type. Return `200` JSON with `Cache-Control: no-store`:

- Invalid, expired, revoked or not visible to this service client: `{"active":false}`. Do not return details of member or MCP tokens.
- Active: `{"active":true,"aud":"https://indexer.example.invalid/","exp":1893456000,"scope":"indexer:read"}` (synthetic expiry). Return the token's stored audience, integer expiration in Unix seconds, and effective scopes. An active token that no longer grants Indexer access must not report `indexer:read`.

Use a non-`200` status for bad service credentials or verification infrastructure errors. Do not report an outage as an inactive access token. The API never caches introspection results.

## Verify the integration

Call `/indexer/v1/status` on the VPS endpoint. It checks API access, not PostgreSQL connectivity or Indexer freshness.

| Check | Expected result |
| --- | --- |
| Browser preflight from the configured frontend requesting `GET` and `Authorization` | `204` with the allowed origin and authorization header permission; no token required |
| Preflight from an unlisted origin | No `Access-Control-Allow-Origin` header |
| Valid Indexer access token with `indexer:read` | `200` with `{"status":"ok"}` |
| Missing or malformed Bearer header in a protected mode | `401` with a `Bearer` challenge |
| Expired, wrong-issuer (JWT), wrong-audience, or invalid token; unrelated ID, refresh, member or MCP token | `401`, `invalid_token` |
| Otherwise valid token without `indexer:read` | `403`, `insufficient_scope` |
| Introspection unavailable or rejected the service's credentials | `503`, `auth_unavailable` |
| No token with `AUTH_PROVIDER=none` | `200`; intentional only on the isolated development instance |

[introspection]: https://www.rfc-editor.org/rfc/rfc7662
[resource]: https://www.rfc-editor.org/rfc/rfc8707
[basic]: https://www.rfc-editor.org/rfc/rfc6749#section-2.3.1
[access-jwt]: https://www.rfc-editor.org/rfc/rfc9068
