package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseKeyValueSlice(t *testing.T) {
	t.Parallel()

	parsed, err := parseKeyValueSlice([]string{"X-Key=alpha", "X-Trace=beta"})
	if err != nil {
		t.Fatalf("parseKeyValueSlice returned error: %v", err)
	}

	if parsed["X-Key"] != "alpha" {
		t.Fatalf("expected X-Key=alpha, got %q", parsed["X-Key"])
	}
	if parsed["X-Trace"] != "beta" {
		t.Fatalf("expected X-Trace=beta, got %q", parsed["X-Trace"])
	}
}

func TestParseKeyValueSliceRejectsInvalidPair(t *testing.T) {
	t.Parallel()

	_, err := parseKeyValueSlice([]string{"broken"})
	if err == nil {
		t.Fatal("expected error for invalid key value pair")
	}
}

func TestPrettyJSON(t *testing.T) {
	t.Parallel()

	result, ok := prettyJSON([]byte(`{"ok":true,"name":"cli"}`))
	if !ok {
		t.Fatal("expected valid JSON")
	}
	if !strings.Contains(result, "\n") {
		t.Fatal("expected pretty output with newline")
	}
}

func TestNormalizeArgsForFlagSet(t *testing.T) {
	t.Parallel()

	args := []string{"local", "--base-url", "http://localhost:8080"}
	got := normalizeArgsForFlagSet(args, 1)

	want := []string{"--base-url", "http://localhost:8080", "local"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestRunOpenAPIRunFailsWhenSpecHasNoPaths(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	specPath := filepath.Join(tmpDir, "spec.yaml")
	configPath := filepath.Join(tmpDir, "config.json")
	spec := "openapi: 3.0.3\npaths: {}\n"
	if err := os.WriteFile(specPath, []byte(spec), 0o644); err != nil {
		t.Fatalf("write spec file: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := Run([]string{
		"openapi", "run",
		"--base-url", "http://localhost:8080",
		"--config", configPath,
		specPath,
	}, &stdout, &stderr)
	if exitCode != 1 {
		t.Fatalf("expected exit code 1, got %d", exitCode)
	}
	if !strings.Contains(stderr.String(), "has no paths") {
		t.Fatalf("expected 'has no paths' in stderr, got: %s", stderr.String())
	}
}

func TestRunOpenAPIRunRequiresBaseURL(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	specPath := filepath.Join(tmpDir, "spec.yaml")
	configPath := filepath.Join(tmpDir, "config.json")
	spec := `openapi: 3.0.3
paths:
  /health:
    get:
      operationId: healthCheck
      responses:
        "201": {}
`
	if err := os.WriteFile(specPath, []byte(spec), 0o644); err != nil {
		t.Fatalf("write spec file: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := Run([]string{
		"openapi", "run",
		"--config", configPath,
		specPath,
	}, &stdout, &stderr)
	if exitCode != 1 {
		t.Fatalf("expected exit code 1, got %d", exitCode)
	}
	if !strings.Contains(stderr.String(), "base URL is required") {
		t.Fatalf("expected base URL error in stderr, got: %s", stderr.String())
	}
}

func TestRunOpenAPIRunSupportsPositionalBaseURL(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	specPath := filepath.Join(tmpDir, "spec.yaml")
	configPath := filepath.Join(tmpDir, "config.json")
	spec := "openapi: 3.0.3\npaths: {}\n"
	if err := os.WriteFile(specPath, []byte(spec), 0o644); err != nil {
		t.Fatalf("write spec file: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := Run([]string{
		"openapi", "run",
		"http://localhost:8080",
		specPath,
		"--config", configPath,
	}, &stdout, &stderr)
	if exitCode != 1 {
		t.Fatalf("expected exit code 1, got %d", exitCode)
	}
	if !strings.Contains(stderr.String(), "has no paths") {
		t.Fatalf("expected 'has no paths' in stderr, got: %s", stderr.String())
	}
}

func TestRunOpenAPIRunWritesReportFileOnFailures(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	specPath := filepath.Join(tmpDir, "spec.yaml")
	configPath := filepath.Join(tmpDir, "config.json")
	reportPath := filepath.Join(tmpDir, "report.json")
	spec := `openapi: 3.0.3
paths:
  /first:
    get:
      operationId: firstCheck
      responses:
        "200": {}
  /second:
    get:
      operationId: secondCheck
      responses:
        "200": {}
`
	if err := os.WriteFile(specPath, []byte(spec), 0o644); err != nil {
		t.Fatalf("write spec file: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := Run([]string{
		"openapi", "run",
		"--base-url", "http://127.0.0.1:1",
		"--config", configPath,
		"--report-file", reportPath,
		specPath,
	}, &stdout, &stderr)
	if exitCode != 1 {
		t.Fatalf("expected exit code 1, got %d", exitCode)
	}
	if !strings.Contains(stderr.String(), "failed operation") {
		t.Fatalf("expected failed operation error in stderr, got: %s", stderr.String())
	}

	reportData, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("expected report file at %s: %v", reportPath, err)
	}

	var report struct {
		TotalOperations  int `json:"total_operations"`
		Executed         int `json:"executed"`
		FailedOperations int `json:"failed_operations"`
		Results          []struct {
			Name   string `json:"name"`
			Passed bool   `json:"passed"`
		} `json:"results"`
	}
	if err := json.Unmarshal(reportData, &report); err != nil {
		t.Fatalf("parse report json: %v", err)
	}

	if report.TotalOperations != 2 {
		t.Fatalf("expected 2 total operations, got %d", report.TotalOperations)
	}
	if report.Executed != 2 {
		t.Fatalf("expected 2 executed operations, got %d", report.Executed)
	}
	if report.FailedOperations < 1 {
		t.Fatalf("expected at least one failure, got %d", report.FailedOperations)
	}
	if len(report.Results) != 2 {
		t.Fatalf("expected 2 result entries, got %d", len(report.Results))
	}
}
