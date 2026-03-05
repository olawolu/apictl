package scenario

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadValidScenario(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "scenario.json")
	payload := `{
  "name": "smoke",
  "steps": [
    {
      "name": "health",
      "method": "get",
      "path": "/health",
      "expect_status": 200
    }
  ]
}`
	if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
		t.Fatalf("write scenario file: %v", err)
	}

	def, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if len(def.Steps) != 1 {
		t.Fatalf("expected one step, got %d", len(def.Steps))
	}
	if def.Steps[0].Method != "GET" {
		t.Fatalf("expected normalized method GET, got %s", def.Steps[0].Method)
	}
}

func TestLoadRejectsMutuallyExclusiveBodyFields(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "scenario.json")
	payload := `{
  "steps": [
    {
      "method": "POST",
      "path": "/users",
      "body": "{}",
      "body_file": "payload.json"
    }
  ]
}`
	if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
		t.Fatalf("write scenario file: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for body and body_file")
	}
}
