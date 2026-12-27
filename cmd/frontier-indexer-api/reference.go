package main

import (
	_ "embed"
	"net/http"
)

const docsPath = "/indexer/docs"
const specPath = "/indexer/openapi.json"
const docsInitPath = "/indexer/docs-init.js"

//go:embed openapi.json
var openAPI []byte

// The standalone asset is pinned by npm version and SRI. Restrict requests from
// the docs page to this API origin so Scalar's client cannot proxy Bearer tokens.
const scalarHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Frontier Indexer API reference</title>
<script defer src="https://cdn.jsdelivr.net/npm/@scalar/api-reference@1.89.0/dist/browser/standalone.js"
  integrity="sha384-xe2T/vWpnA8/GyHv6E94/qAF/Ajwj9UzVI2Q5fRon0voFzu5RRIIc+3+XDsFp5zB" crossorigin="anonymous"></script>
<script defer src="/indexer/docs-init.js"></script>
</head>
<body>
<div id="api-reference"></div>
<noscript>Enable JavaScript for Scalar, or <a href="/indexer/openapi.json">read the OpenAPI document</a>.</noscript>
</body>
</html>`

const scalarInit = `Scalar.createApiReference('#api-reference', {
  url: '/indexer/openapi.json',
  proxyUrl: '',
  persistAuth: false,
  withDefaultFonts: false,
  telemetry: false,
});`

const scalarCSP = "default-src 'none'; script-src 'self' https://cdn.jsdelivr.net; style-src 'self' 'unsafe-inline'; " +
	"connect-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; worker-src blob:; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func servePublicReference(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	switch r.URL.Path {
	case docsPath:
		w.Header().Set("Content-Security-Policy", scalarCSP)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(scalarHTML))
	case docsInitPath:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write([]byte(scalarInit))
	case specPath:
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(openAPI)
	default:
		return false
	}
	return true
}
