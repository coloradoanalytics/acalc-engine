# Calculation API

The HTTP/JSON API that acalc-engine serves to Acalc clients. It is the same
for every engine: what a request document contains and what a result means
is defined by the engine's own API documentation. This document covers the
transport: routes, jobs, events, results, artifacts and errors. It
continues the transport of the single-engine service's contract revision 1.1,
so clients written for that service keep working against the default engine.

## Address and conventions

Default base URL: `http://127.0.0.1:8343`, set with `[api]` in
`acalc-engine.toml` or `--api-host` / `--api-port`.

- UTF-8 JSON; requests containing JSON use `Content-Type: application/json`.
- JSON names use `snake_case`. Clients ignore unknown response fields.
- Timestamps are RFC 3339 UTC strings.
- Calculation IDs are allocated by the service and opaque. Follow returned
  links; do not construct paths from IDs.
- Requests with an `Origin` header are refused (`403
  browser_origin_rejected`): the API has no browser or CORS mode.

## Endpoints

| Method and route | Success | Purpose |
| --- | --- | --- |
| `GET /healthz` | `200` JSON | Readiness, key requirement, role and engines. Needs no key. |
| `GET /v1/engines` | `200` JSON | The configured engines, their state, identity and links. |
| `GET /v1/engines/{engine}/capabilities` | `200` JSON | An engine's capability document, with this service's `transport`. |
| `POST /v1/engines/{engine}/calculations` | `202` snapshot | Submit a calculation to an engine. |
| `GET /v1/capabilities` | `200` JSON | The default engine's capabilities. |
| `POST /v1/calculations` | `202` snapshot | Submit to the default engine. |
| `GET /v1/calculations/{id}` | `200` snapshot | Poll state and progress. |
| `GET /v1/calculations/{id}/events` | `200` SSE | Periodic snapshots and the terminal state. |
| `GET /v1/calculations/{id}/results` | `200` result | The result of a completed calculation. |
| `GET /v1/calculations/{id}/artifacts/{name}` | `200` file | One artifact of a completed calculation, such as an area raster. |
| `DELETE /v1/calculations/{id}` | `200` snapshot | Cancel unfinished work. |

The saved default engine serves the unprefixed routes for older clients. On a
fresh installation ISO is preferred when installed; a room-only installation
uses room. Existing saved defaults remain unchanged. New clients select a
compatible engine explicitly and follow its per-engine capability and calculation
links; the service never chooses an engine by inspecting a calculation payload.
This edition has no farm routes.

`GET /healthz`:

```json
{"status":"ok","service":"acalc-engine","version":"0.1.2","key_required":false,
 "role":"calculation","accepts_farm_work":false,"default_engine":"iso",
 "engines":[{"name":"iso","state":"ready","version":"0.1.0"}],
 "method":"ISO 9613-2:2024","atmosphere":"ISO 9613-1:1993"}
```

`role` is always `calculation`; `key_required` and `accepts_farm_work` are always false.

`version` at the top level identifies the service. Each `engines[].version`
identifies that engine's own ready `hello` handshake; it is null until the engine
is ready, and is cleared if the engine stops, fails or is reconfigured.
Health returns cached state and never starts an engine.

`GET /v1/engines` attempts to warm enabled engines concurrently (at most four
startups at once, with a shared five-second/request deadline). Disabled engines
remain listed and are never started. A slow or failed engine does not prevent
other engines from being listed. States are `stopped`, `starting`, `ready`,
`failed` and `disabled`; `message` provides a readable diagnostic.

Each entry contains `name` (the configured key), `default`, `enabled`, `state`,
`message`, `engine`, `title`, `version`, `method`, `atmosphere`, `build_revision`,
`workers`, and `links.capabilities` / `links.calculations`. Identity/method fields
come from that entry's own ready handshake, never from the default engine or
service; unavailable fields are null. Follow the per-engine capability link for
its complete supported calculation profile, including `implementation.version`.
Links remain origin-relative. The unprefixed capability/submission routes still
use the configured default engine for older clients.

Multiple calculation families may be listed together, such as `engine-iso` and
`engine-room`. Fetch each selected entry's complete capability document to check
supported calculations, geometry and bands. A room engine need not expose ISO's
atmospheric-absorption fields or ISO result schema. An unavailable or disabled
selected engine fails explicitly; it never falls back to the default engine.

## Submitting

The body is the engine's request document. The engine validates it before a
job exists: an invalid request creates no job and gets `400 invalid_json`
(malformed JSON, wrong structural types, unknown or duplicate fields) or
`422 invalid_input` / `unsupported`. A valid submission returns `202` with
`Location: /v1/calculations/{id}` and the first snapshot. It can still fail
later; that failure is in its terminal snapshot. Submission is not
idempotent: retrying POST creates another job.

## Job states and snapshots

```text
running -> completed
        |-> failed
        `-> cancelled
```

Terminal states are final. `DELETE` asks for cancellation: the snapshot keeps
`state: "running"` with `progress.phase: "cancelling"` until the engine has
stopped, then turns `cancelled`. Repeating DELETE is idempotent; a calculation
that completed first stays completed. Cancelled and failed work exposes no
result. Disconnecting from events does not cancel.

```json
{
  "id": "opaque-calculation-id",
  "engine": "iso",
  "state": "running",
  "progress": {"total_task_points": 2, "completed_task_points": 1, "percent": 50, "phase": "propagation"},
  "created_at": "2026-10-16T18:00:00.000Z",
  "updated_at": "2026-10-16T18:00:00.125Z",
  "sequence": 3,
  "links": {
    "status": "/v1/calculations/opaque-calculation-id",
    "events": "/v1/calculations/opaque-calculation-id/events",
    "results": "/v1/calculations/opaque-calculation-id/results"
  }
}
```

- `progress` is the engine's progress object. Every engine gives `percent`
  (below 100 until the result is complete) and `phase` (display text only);
  engine-iso also gives task points, path counts and a model summary (see its
  API.md). Use `state` for the lifecycle, never `phase`.
- `sequence` increases with every change; periodic events may repeat it.
- `finished_at` appears in terminal snapshots; `error` (a diagnostic) in
  failed and cancelled ones.
- A `completed` snapshot lists `artifacts`: `[{"name","href","media_type","bytes"}]`.
  They are published atomically with completion, so every listed link is
  downloadable once the state is `completed`.

## Server-sent events

`GET .../events` sends the current snapshot at once (event `progress`, or the
terminal state's name), then the latest snapshot every 500 ms while it
changes, and the terminal snapshot promptly; the stream then closes. Each
event's `id` is the snapshot's `sequence`. There is no replay. Slow
subscribers never hold up calculations.

## Results and artifacts

`GET .../results` returns the result document with the engine's media type
(JSON for engine-iso) once the job is `completed`; otherwise `409
results_unavailable`. Artifacts are downloaded from the `href`s listed in the
completed snapshot (and, for engine-iso, inside the result).

## Diagnostics and status codes

```json
{"error": {"code": "unsupported", "message": "…", "field": "sources[0]"}}
```

`code` and `message` are always present; `field` is an optional input
location. Clients key behaviour on status and code, not on wording.

| HTTP | Codes / meaning |
| --- | --- |
| `400` | `invalid_json`: malformed JSON, wrong structural types, unknown or duplicate fields. |
| `403` | `browser_origin_rejected`. |
| `404` | `not_found`: unknown route or engine, or an unknown, evicted or pre-restart calculation. |
| `409` | `results_unavailable`: the calculation has no completed result. |
| `413` | `request_too_large`: the body exceeds `max_request_bytes`. |
| `415` | `content_type`: JSON media type required. |
| `422` | `invalid_input` or `unsupported`, detected before acceptance. |
| `503` | `job_capacity` (with `Retry-After`), `shutting_down`, or `engine_unavailable` (the engine is disabled or fails to start). |
| `500` | `internal_error`. |

Failures after acceptance appear in an HTTP-200 status snapshot with
`state: "failed"`. Codes include the engine's (for engine-iso
`calculation_failed`, `unsupported`, `invalid_input`, `nonfinite_result`,
`internal_error`) and `engine_stopped`, when the engine program stopped
during the calculation; cancellation uses `cancelled`.

## Retention, shutdown and client workflow

Defaults: 32 MiB request bodies, 16 calculations running at once, 128 jobs
retained in memory; all three are set on the admin pages. When room is needed
the oldest finished job is dropped; running jobs never are. If every slot is
busy, submission gets `503 job_capacity` with `Retry-After`. Jobs live in
memory: a restart loses them, and an unknown ID does not prove that its
calculation failed. Fetch and keep completed results promptly. Stopping
acalc-engine (SIGINT/SIGTERM) refuses new submissions, cancels running jobs
and closes event streams.

A client should:

1. Read `/healthz` and the engine's capabilities; check the inputs it needs.
2. POST once and keep the returned ID and links.
3. Follow events or poll status; show `percent` as progress and `phase` as
   activity text.
4. On `completed`, fetch and keep the result and artifacts. On `failed`, show
   the diagnostic; on `cancelled`, stop.
5. To cancel, DELETE the status link. After a network interruption, recover
   the job with GET instead of submitting it again.
