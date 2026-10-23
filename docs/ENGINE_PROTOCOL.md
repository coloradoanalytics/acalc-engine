# Engine protocol, version 1

How `acalc-engine` controls a calculation engine such as `engine-iso` or
`engine-room`. An
engine is a local program that acalc-engine starts as a child process and
talks to over the child's **standard input and output**. Engines never open
network ports: acalc-engine serves local clients.

Standard input and output work the same on Linux, macOS and Windows, need no
port allocation, can't be reached from another machine, and end the engine
when the controller dies (its standard input closes).

## Starting an engine

acalc-engine runs `<path> [args…] [--threads N]`. `args` come from the
engine's settings; `--threads N` is added only when a thread count is set and
asks the engine to use N CPU workers (an engine must accept it). The engine:

- reads requests from standard input and writes replies to standard output,
  and writes nothing else to standard output;
- may write log text to standard error, which acalc-engine keeps and shows on
  the engine's page;
- cancels its work and exits when standard input reaches end of file.

## Frames

Both directions use the same frame: one line of JSON, the **header**, ending
with `\n`, followed by exactly `size` bytes of **payload** when the header
has a `size` member. A header is a JSON object on one line (JSON never needs
a raw newline). Payloads carry request documents, results, rasters and work
item data as raw bytes, never re-encoded.

```text
{"id":7,"op":"calculate","artifact_base":"/v1/calculations/abc/artifacts/","size":1234}\n
<1234 bytes: the calculation request>
```

Every controller frame is a request with a unique `id` (a positive integer)
and an `op`. Every engine frame carries the `id` of the request it answers:

- **events** have an `event` member and may come any number of times;
- the **final** frame has `ok` (a JSON value, often `null`) or `error`, a
  diagnostic `{"code","message","field"?}`. Each request gets exactly one
  final frame, after its events.

Frames of different requests may interleave. An engine must handle requests
concurrently: a long calculation must not hold up `hello`, `cancel` or other
calculations.

## Operations

### `hello`

The engine's identity. acalc-engine sends it once after starting the engine.

```json
{"protocol":1,"engine":"engine-iso","version":"0.1.0",
 "build_revision":"sha256:…","workers":8,
 "title":"ISO 9613-2:2024 outdoor sound propagation",
 "divisible":true,"method":"ISO 9613-2:2024","atmosphere":"ISO 9613-1:1993"}
```

`protocol` must be `1`. `build_revision` identifies the engine's exact
calculation code. Other members, including `divisible`, are informational in Community.

### `capabilities`

`ok` is the engine's capability document, served to clients as
`GET /v1/engines/{name}/capabilities`. acalc-engine adds its own `transport`
member.

Capability documents and calculation payloads are engine-owned. A service can
host different calculation families concurrently without sharing their numerical
schemas. Clients must check the chosen engine's supported profile and use its
per-engine HTTP links. For a monolithic engine such as the room engine, `hello`
reports `divisible: false`; implementing this protocol does not imply support for
Pro's separate farm operations.

### `calculate`

Payload: the request document. Optional `artifact_base`: the URL path under
which acalc-engine will serve this job's artifacts, for links inside the
result.

1. The engine validates the request. If it is invalid the final frame is an
   error at once, and no job is created. Error code `invalid_json` becomes
   HTTP 400 for the client, `internal_error` 500, anything else 422.
2. Otherwise it sends event `accepted` with `progress` (see below) and starts.
3. While it works it sends event `progress` with `progress`. Engines should
   send at most a few per second; acalc-engine republishes the latest.
4. Event `artifact` (`name`, `media_type`, `size` + payload) once per
   artifact, such as an area raster.
5. Final `ok`: `{"progress":{…},"media_type":"application/json"}` with the
   result document as payload; or an error. A cancelled calculation ends with
   error code `cancelled`.

`progress` is an engine-defined object shown to clients as the snapshot's
`progress`. It should contain `percent` (0–100, below 100 until the result is
complete) and `phase` (a short activity label).

### `cancel`

`{"op":"cancel","target":<id>}` asks the engine to stop request `target`. The
reply is `ok: null` at once; the target's own final frame follows when its
work has stopped (error `cancelled`, unless it finished first). Cancelling an
unknown or finished request does nothing.

## Versioning

A change that an older controller or engine would misread needs a new
`protocol` number. New optional members and new operations do not; an engine
answers an operation it doesn't know with error `unknown_operation`.
