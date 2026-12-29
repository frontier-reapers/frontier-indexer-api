package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPublicReference(t *testing.T) {
	h := routes(nil, testDataConfig(authJWT), fixtureStore{}, nil)
	for _, tt := range []struct{ path, contentType, marker string }{
		{docsPath, "text/html; charset=utf-8", "integrity=\"sha384-"},
		{docsInitPath, "text/javascript; charset=utf-8", "proxyUrl: ''"},
		{specPath, "application/json", `"openapi": "3.1.0"`},
	} {
		w := callRoute(h, "GET", tt.path, "")
		if w.Code != 200 || w.Header().Get("Content-Type") != tt.contentType || !strings.Contains(w.Body.String(), tt.marker) {
			t.Errorf("public reference unavailable at %s (status %d)", tt.path, w.Code)
		}
		if w := callRoute(h, "POST", tt.path, ""); w.Code != 401 {
			t.Errorf("unexpected public method at %s: %d", tt.path, w.Code)
		}
	}
	if policy := callRoute(h, "HEAD", docsPath, "").Header().Get("Content-Security-Policy"); !strings.Contains(policy, "connect-src 'self';") {
		t.Fatal("Scalar can connect to external origins")
	}
}

func TestOpenAPICoversDataRoutes(t *testing.T) {
	var spec struct {
		Paths    map[string]map[string]json.RawMessage
		Security []map[string][]string
	}
	if err := json.Unmarshal(openAPI, &spec); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{charactersPath, characterDetailPath, assembliesPath, assemblyDetailPath, manifestsPath, manifestDetailPath, tribesPath, tribeDetailPath, overviewPath, searchPath, killsPath, bySystemPath, "/indexer/v1/status"} {
		if spec.Paths[path]["get"] == nil {
			t.Errorf("OpenAPI omits GET %s", path)
		}
	}
	if _, present := spec.Paths["/v1/status"]; present {
		t.Error("OpenAPI still contains the removed legacy status route")
	}
	if len(spec.Security) != 1 || spec.Security[0]["bearerAuth"] == nil || !strings.Contains(string(openAPI), requiredScope) {
		t.Fatal("OpenAPI does not document Bearer authentication and scope")
	}
}
