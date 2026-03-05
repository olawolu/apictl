# apictl

`apictl` is a lightweight CLI for quickly validating HTTP APIs.

It supports ad-hoc requests, reusable profiles, OpenAPI-driven smoke runs, and JSON reports.

## Why this exists

Manual endpoint verification with `curl` gets noisy fast: repeated headers, auth context, tenant context, and lots of copy/paste.

`apictl` keeps that workflow simple:
- run one-off requests quickly,
- reuse profile defaults,
- run an OpenAPI spec against a live base URL,
- get a clean summary + report file.

## Features

- `request` command for ad-hoc endpoint calls
- Profile management (`set`, `use`, `list`, `show`, `delete`)
- OpenAPI run mode (YAML/JSON)
- Default all-operations execution with per-operation pass/fail output
- JSON report output for each OpenAPI run

## Build

```bash
go build -o ./bin/apictl ./cmd/apictl
```

## Quick start

### 1. Configure a profile

```bash
./bin/apictl profile set local \
  --base-url http://localhost:8080 \
  --header X-PAGRIN-API-KEY=your-key \
  --header X-Tenant-ID=tenant-id
```

### 2. Run a single request

```bash
./bin/apictl request --profile local --expect-status 200 GET /health
```

### 3. Run OpenAPI smoke checks

Flag form:

```bash
./bin/apictl openapi run \
  --base-url http://localhost:8080 \
  --report-file ./reports/smoke.json \
  /Users/gb/catenarylabs/pagrin-core/docs/swagger.yaml
```

Positional form:

```bash
./bin/apictl openapi run \
  http://localhost:8080 \
  /Users/gb/catenarylabs/pagrin-core/docs/swagger.yaml
```

## Config path

Default config path:

- `~/.apictl/config.json`

Override config path with:

- `--config /path/to/config.json`
- `APICTL_CONFIG=/path/to/config.json`

## OpenAPI run behavior

- Runs all operations by default
- Prints one pass/fail line per operation
- Writes a JSON report file
- Returns non-zero exit code if any operation fails

Useful flags:

- `--report-file` set report output path
- `--fail-fast` stop on first failure
- `--verbose` print full request/response details
- `--header key=value` inject/override headers

## Commands

- `request`: execute one HTTP request
- `profile set`: create/update a profile
- `profile use`: set active profile
- `profile list`: list configured profiles
- `profile show`: show a profile (or active profile)
- `profile delete`: delete a profile
- `scenario run`: execute a JSON scenario file
- `openapi run`: execute generated checks from an OpenAPI spec

## Development

```bash
go test ./...
```
