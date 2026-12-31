# AGENTS.md

This file provides guidance to AI coding agents when working with code in this repository.

## Overview

auditory is a distributed audit log. The module is `github.com/IsaacDSC/auditory` (Go 1.26). HTTP uses the standard library. The persisted Raft log is the WAL. The leader publishes Parquet to an S3-compatible bucket with the AWS SDK.

Three binaries share `internal/` and `pkg/`:

- **Node** (`cmd/node`) is one member of the 5-node Raft cluster. Any node accepts `POST /audit` and `POST /audit/bulk`. A follower forwards the write to the leader over gRPC. Success is returned only after the majority commits the WAL entry. Node HTTP has no authentication. Compose publishes node 1 on `localhost:8080` for local checks.
- **Control plane** (`cmd/control-plane`) is the project entry. `CONTROL_PROJECTS` and `CONTROL_NODES` are required. `GET /ping` without `Authorization` answers `pong` and does not call a node. Other calls need Basic Auth from that catalog. After auth, `POST /audit`, `POST /audit/bulk`, and `GET /ping` are forwarded to the next node, without the `Authorization` header. A missing or invalid credential answers `401`, `unauthorized`, and `WWW-Authenticate: Basic realm="auditory"`.
- **Data plane** (`cmd/data-plane`) is a reverse proxy. It posts `http_request` before calling the target and `http_response` before returning the response. A failed commit answers `503` and `audit commit failed`. It still calls a node directly and does not use the control plane.

The root `main.go` is a scratch program. It is not a service entrypoint. `cmd/echo` answers the received request and is used by compose.

## Commands

```sh
go run ./cmd/node                   # one cluster node; NODE_ID and NODE_PEERS are required
CONTROL_PROJECTS='{"local":[{"user":"local","pass":"local"}]}' CONTROL_NODES=http://localhost:8080 PORT=8083 go run ./cmd/control-plane
TARGET_URL=http://localhost:8081 AUDIT_URL=http://localhost:8080 go run ./cmd/data-plane
make run                            # 5 nodes, MinIO, echo, control plane, data plane
make load                           # Vegeta against the control plane; writes docs/perf/001-carga-e-custo.md
go test -v -race ./...              # all tests, including the load scenarios
go test ./internal/store -run TestName
make mocks                          # regenerate gomock files (`go generate ./...`)
make lint                           # golangci-lint
make ci                             # gofmt, vet, lint, short tests, build
```

Local object storage uses the defaults in `internal/cfg/app.go`: endpoint `http://localhost:9000`, bucket `auditory-bucket`, access key and secret `minioadmin`, path-style addressing on.

## Runtime prerequisites and gotchas

- **Node config** is loaded once via `cfg.InitConfig` (`cleanenv`). Prefixes are `APP_`, `BUCKET_`, `TASKS_`, and `NODE_`. `NODE_ID` and `NODE_PEERS` are required. The process exits when either is missing.
- **`NODE_HTTP_ADDR` defaults to `:8080`.** Raft listens on `NODE_RAFT_ADDR` (default `:7000`). gRPC forwarding listens on `NODE_GRPC_ADDR` (default `:7100`).
- **`NODE_PEERS`** is `id=raftAddr=grpcAddr` separated by commas, including the local node. Only node 1 sets `NODE_BOOTSTRAP=true`, and bootstrap runs only when `data/<node-id>/` has no log yet.
- **WAL path** is `data/<node-id>/`, relative to the process working directory, unless `NODE_DATA_DIR` is set. Compose mounts `/data` and sets `NODE_DATA_DIR=/data`.
- **Data plane** requires `TARGET_URL` and `AUDIT_URL` and exits if either is missing. `PORT` defaults to `8080` and is prefixed with `:`. It calls `cfg.InitConfig` so `APP_REPLACED_AUDIT` is read. The default mask text is `[REDACTED]`.
- **Control plane** exits when `CONTROL_PROJECTS` or `CONTROL_NODES` is missing or invalid, including a repeated user. `PORT` defaults to `8080`. Compose publishes it on `localhost:8083` with user `local` and password `local`.
- **Node routes still check no auth.** Compose publishes node 1 on `localhost:8080` so the old Bruno checks can call the node directly.
- **The cluster does not deduplicate.** Replaying the same event writes another index.
- **Commit timeout** is 5s and has no env. No majority or timeout returns `409` and `commit unavailable`. A follower that cannot reach the leader returns `503` and `leader unavailable`.

## Architecture

Node: `cmd/node/main.go` builds the S3 client and the Raft node, then registers each handler on `http.ServeMux`. Handlers return `(pattern, handler)` and `main` calls `mux.HandleFunc`.

Current node routes:

| Pattern | Handler | Result |
| --- | --- | --- |
| `POST /audit` | `handle.AuditStore` | `201` with `index`, `400` on invalid JSON or metadata, `409` when the commit is unavailable, `503` when the leader is unavailable |
| `POST /audit/bulk` | `handle.AuditBulk` | `201` with `first_index` and `last_index`; 1 to 100 events; one invalid item rejects the batch |
| `POST /manual-backup` | `handle.ManualBackup` | `200` JSON of the merge; a follower forwards to the leader |
| `POST /manual-store` | `handle.ManualStore` | same merge as manual backup |
| `GET /ping` | `handle.Health` | `200` and body `pong` |

`POST /audit` copies `X-Request-ID` and `X-Correlation-ID` into the metadata when those headers are present, before `MetadataAudit.Validate`. Required metadata fields are `key`, `event_name`, `request_id`, and `correlation_id`. Missing `event_at` is filled by the leader with UTC commit time.

The Raft transport stays on the hashicorp/raft TCP transport. gRPC carries only `Append` and `Publish`.

The leader publishes Parquet when `TASKS_MERGE_PERIOD` (default `30s`) elapses or pending committed bytes reach `TASKS_MERGE_BYTES` (default `8388608`). The object key is `audits/<first>-<last>.parquet`. Columns are `index`, `key`, `event_name`, `request_id`, `correlation_id`, `event_at`, and `data`. After `PutObject` succeeds, the published index is appended and each node truncates the WAL through that index. A failed upload returns `500` and leaves the WAL in place. `BUCKET_EXPIRES_STORE_DAYS` (default 365) sets object expiry.

Data plane: `cmd/data-plane/main.go` parses `TARGET_URL` and `AUDIT_URL` and serves `proxy.AuditProxy`. The proxy reads the request body, restores it, and calls the request callback. The request proceeds only after `http_request` returns `201`. `ModifyResponse` reads the response body, restores it, and calls the response callback. The client receives the target response only after `http_response` returns `201`.

`HttpOnCallService` takes the client id from `X-Client-ID` (or `unknown`), the request id from `X-Request-ID` (or a generated `20060102150405.000000000`), and the correlation id from `X-Correlation-ID` (or `unknown`). It masks headers and query names listed in `APP_REPLACED_AUDIT` (comma-separated, case-insensitive).

Compose publishes node 1 on `localhost:8080`, the data plane on `localhost:8082`, and the control plane on `localhost:8083`. Each node, the control plane, and MinIO are limited to 0.5 CPU and 512 MiB. `make load` calls the control plane with `LOAD_USER` and `LOAD_PASS`, measures the highest rate at which every write of that step was committed, and only while node 1 is the leader. The report records average CPU, max memory, and disk for each node, MinIO, and the control plane. There is no cloud price.

Cross-cutting packages: `pkg/clock` (`Now` and `SetNow`, UTC), `pkg/mu` (mutex per key), `pkg/ctxkey` (client id, request id, correlation id on the context).

## HTTP handler conventions

Node handlers decode JSON with `json.NewDecoder`, answer errors with `http.Error`, and write success bodies with `w.Write`.

- Register the route with the pattern the handler returns. Do not hard-code a second path in `main`.
- `POST /audit` and `POST /audit/bulk` return `201` and a JSON body. Manual backup and manual store return `200` and a JSON body.
- A handler depends on a small interface declared next to it. Tests use the generated mock in `mocks/`.
- After changing a mocked interface, run `make mocks` and commit the generated file with the interface change.

## Tests

Follow the package you are editing: table tests, `httptest` for handlers, `gomock` for handler and service dependencies, `clock.SetNow` when the assertion depends on the date.

S3 unit tests inject a mock `S3Client` through `NewS3BucketStoreWithClient`. `make test` and `make ci` pass `-short`, and scenarios `001-29` and `001-30` skip in that mode. The full suite, `go test -v -race ./...`, still runs `001-29` with `make load`, so Docker must be available for that command. GitHub Actions runs `make ci` and `govulncheck` on pull requests and on pushes to `main`, and builds the Docker image. The workflow does not publish the image.

Generated mocks live beside the interface (`mocks/mock_*.go`) and use `go.uber.org/mock`.

## Spec workflow

`docs/specs/` holds implementation specs. `docs/rfc/` holds the design decision of an issue. `docs/adr/` holds a decision that is hard to reverse, surprising, and the result of a tradeoff. A new spec is a pair: `docs/specs/NNN-slug.md` (contracts and implementation details) and `docs/specs/NNN-slug.feature` (BDD). The shared agent workflow lives in `.agents/`. `/run` takes one issue from the RFC to the pull request, with a human confirmation at each step. `/grill-me` asks in blocks of selectable options, and the user can pick an option or describe the answer. The steps are `/rfc`, `/spec`, `/adr`, `/tdd` (tests from the `.feature` before the code), then a draft pull request with that documentation, `/implement-spec`, `make ci`, then the same pull request marked ready for review. `/spec-tests` is the same step as `/tdd`. Usage: `usage-ai.md`.
