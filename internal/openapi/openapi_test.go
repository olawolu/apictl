package openapi

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPlanGeneratesSteps(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	specPath := filepath.Join(tmpDir, "spec.yaml")
	spec := `openapi: 3.0.3
paths:
  /health:
    get:
      operationId: healthCheck
      responses:
        "200": {}
  /users/{id}:
    parameters:
      - name: id
        in: path
        required: true
        schema:
          type: string
    get:
      responses:
        "200": {}
        "404": {}
  /users:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
      responses:
        "201": {}
        "400": {}
`
	if err := os.WriteFile(specPath, []byte(spec), 0o644); err != nil {
		t.Fatalf("write spec file: %v", err)
	}

	plan, err := LoadPlan(specPath, "http://localhost:8080")
	if err != nil {
		t.Fatalf("LoadPlan returned error: %v", err)
	}

	if len(plan.Steps) != 3 {
		t.Fatalf("expected 3 steps, got %d", len(plan.Steps))
	}

	if plan.Steps[0].Method != "GET" || plan.Steps[0].Path != "/health" {
		t.Fatalf("unexpected first step: %#v", plan.Steps[0])
	}

	if plan.Steps[1].Method != "POST" || plan.Steps[1].Path != "/users" {
		t.Fatalf("unexpected second step: %#v", plan.Steps[1])
	}
	if string(plan.Steps[1].Body) != "{}" {
		t.Fatalf("expected generated body {}, got %q", string(plan.Steps[1].Body))
	}
	if plan.Steps[1].Headers["Content-Type"] != "application/json" {
		t.Fatalf("expected Content-Type application/json, got %q", plan.Steps[1].Headers["Content-Type"])
	}

	if plan.Steps[2].Method != "GET" || plan.Steps[2].Path != "/users/sample" {
		t.Fatalf("unexpected third step: %#v", plan.Steps[2])
	}
}

func TestResponseExpectationMatch(t *testing.T) {
	t.Parallel()

	expect := ResponseExpectation{
		Codes:   map[int]struct{}{200: {}},
		Classes: map[int]struct{}{4: {}},
	}

	if !expect.Match(200) {
		t.Fatal("expected status 200 to match")
	}
	if !expect.Match(404) {
		t.Fatal("expected status 404 to match")
	}
	if expect.Match(500) {
		t.Fatal("expected status 500 not to match")
	}
}
