# API Test CLI Requirements

Date: March 5, 2026
Owner: Platform Engineering
Status: Draft (MVP Approved for Build)

## 1. Problem Statement

Testing backend endpoints currently requires repeated manual `curl` construction, copied headers, and ad-hoc payload handling. This introduces avoidable cognitive load, slower iteration, and inconsistent test execution across engineers.

## 2. Objective

Provide an agnostic command-line tool that standardizes endpoint testing workflows while remaining independent from backend internals and framework-specific assumptions.

## 3. Scope

In scope (MVP):
- Single-request execution against any HTTP endpoint.
- Reusable profiles for base URL, default headers, and timeout.
- Request-level overrides for headers, query params, body, and timeout.
- Optional expected status assertion to fail fast in local scripts.
- Readable output with JSON pretty-printing.
- OpenAPI spec-driven smoke execution using `base_url + spec.yaml`.

Out of scope (MVP):
- Scenario orchestration across multiple requests.
- JSONPath/body assertion engine.
- Load/performance testing.

## 4. Users

- Backend engineers validating endpoint behavior during implementation.
- QA engineers running deterministic sanity checks.
- DevOps/platform engineers performing operational endpoint checks.

## 5. Design Constraints

- Must be agnostic: no coupling to project-specific handlers, stores, or middleware types.
- Must run as a standalone Go module in a dedicated subdirectory.
- Must avoid introducing cognitive complexity in command syntax.
- Must support local and remote environments via profile abstractions.

## 6. Functional Requirements

FR-1 Profile Management
- CLI SHALL support create/update, select active, list, inspect, and delete profile operations.
- Profile SHALL include `base_url`, optional default headers, and optional timeout.

FR-2 Request Execution
- CLI SHALL execute HTTP requests with METHOD + PATH input.
- CLI SHALL support both absolute URLs and relative paths resolved against profile/base URL.
- CLI SHALL support repeatable `--header key=value` and `--query key=value` flags.
- CLI SHALL support `--body` and `--body-file` (mutually exclusive).

FR-3 Assertions
- CLI SHALL support `--expect-status <code>`; mismatch SHALL return non-zero exit code.

FR-4 Output
- CLI SHALL print request metadata (method, URL), response status, and duration.
- CLI SHALL print response body.
- CLI SHALL pretty-print valid JSON by default, with opt-out.
- CLI SHALL optionally print response headers.

FR-5 Configuration Resolution
- CLI SHALL resolve config path in this order:
  1. `--config`
  2. `APICTL_CONFIG` environment variable
  3. Default `~/.apictl/config.json`

FR-6 OpenAPI Run Mode
- CLI SHALL accept an OpenAPI YAML/JSON file and a base URL argument to generate executable operations.
- CLI SHALL generate request inputs from parameter defaults/examples where available.
- CLI SHALL evaluate each operation response against status codes declared in the OpenAPI `responses` block.
- CLI SHALL execute all operations by default and print a per-operation pass/fail line.
- CLI SHALL write a JSON execution report file containing summary and per-operation outcomes.
- CLI SHALL return non-zero exit code if one or more operations fail expectation checks.

## 7. Non-Functional Requirements

NFR-1 Reliability
- CLI SHALL use request timeouts and fail with explicit errors.

NFR-2 Portability
- CLI SHALL compile on macOS/Linux/Windows using standard Go toolchain.

NFR-3 Maintainability
- Implementation SHALL prefer Go standard library where practical.
- Code SHALL include unit tests for parser/URL-building behaviors.

NFR-4 Safety
- CLI SHALL not log or persist sensitive values except user-supplied profile config.

## 8. Success Criteria

- Engineers can run authenticated endpoint checks in <= 1 command after profile setup.
- New engineer setup time for endpoint testing reduced to < 10 minutes.
- No project-specific logic required to target external APIs.

## 9. CLI UX Examples

```bash
apictl profile set local --base-url http://localhost:8080 --header X-API-KEY=secret
apictl profile use local
apictl request --expect-status 200 GET /health
apictl request --query limit=20 --query status=active GET /v1/items
apictl request --body-file ./payload.json --expect-status 201 POST /v1/items
apictl openapi run --base-url http://localhost:8080 ./docs/swagger.yaml
apictl openapi run --base-url http://localhost:8080 --report-file ./reports/smoke.json ./docs/swagger.yaml
```

## 10. Risks and Mitigations

Risk: Profile drift across environments.
Mitigation: Explicit `profile show` output and config-path override support.

Risk: Hidden failures in script usage.
Mitigation: Non-zero exit on status assertion mismatch and request execution errors.

Risk: Scope creep (turning into full API platform).
Mitigation: Keep MVP focused on low-overhead request testing; phase advanced features later.

## 11. Future Phases

Phase 2:
- Request collections and named scenarios.
- Response assertions (field existence/value checks).

Phase 3:
- Optional auth helpers (OAuth/JWT minting plugins) without hard-coding provider logic.
- Deeper OpenAPI `$ref` resolution and schema-aware payload synthesis.
