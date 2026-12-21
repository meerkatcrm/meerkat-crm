package routes

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The committed spec is the contract the frontend's types are generated from, so
// it must match the operations.
func TestOpenAPISpecIsCurrent(t *testing.T) {
	want, err := OpenAPISpec()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../docs/openapi.json")
	if err != nil {
		t.Fatalf("read docs/openapi.json: %v (run make openapi)", err)
	}
	if string(got) != string(want) {
		t.Fatal("docs/openapi.json is out of date: run make openapi, then commit it and frontend/src/types/generated/api.ts")
	}
}

// What the spec says an operation needs must be what the middleware of its group
// asks for: nothing on the public routes, a session on the administrators' ones
// (API tokens are refused there), and the spec's default everywhere else.
func TestOpenAPISpecDeclaresTheAuthenticationEachGroupEnforces(t *testing.T) {
	doc, err := OpenAPISpec()
	require.NoError(t, err)
	var spec struct {
		Security []map[string][]string
		// A path item may hold more than operations (parameters, a summary), so
		// its values are decoded per HTTP method below.
		Paths map[string]map[string]json.RawMessage
	}
	require.NoError(t, json.Unmarshal(doc, &spec))
	require.Equal(t, []map[string][]string{{"bearerToken": {}}, {"sessionCookie": {}}}, spec.Security)

	methods := map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true}
	for path, item := range spec.Paths {
		for method, raw := range item {
			if !methods[method] {
				continue
			}
			var op struct {
				Security *[]map[string][]string
			}
			require.NoError(t, json.Unmarshal(raw, &op))
			key := strings.ToUpper(method) + " /api/v1" + path
			switch {
			case publicRoutes[key]:
				if assert.NotNil(t, op.Security, "%s is public, the spec must say so", key) {
					assert.Empty(t, *op.Security, key)
				}
			// The MCP switch refuses API tokens too: a token must not let itself in.
			case strings.HasPrefix(path, "/admin/"), key == "PATCH /api/v1/users/mcp":
				if assert.NotNil(t, op.Security, "%s refuses API tokens, the spec must say so", key) {
					assert.Equal(t, []map[string][]string{{"sessionCookie": {}}}, *op.Security, key)
				}
			default:
				assert.Nil(t, op.Security, "%s must keep the spec's default authentication", key)
			}
		}
	}
}
