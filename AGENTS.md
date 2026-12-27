# plugin-display — agent rules

> The org rulebook is the umbrella [`AGENTS.md`](https://github.com/opencharly/opencharly/blob/main/AGENTS.md)
> (opencharly/opencharly). It governs this repo. This file adds the rules only this repo has; read
> the org rulebook first. The D-numbers are rows of the umbrella's
> [`DESIGN.md`](https://github.com/opencharly/opencharly/blob/main/DESIGN.md).

## C0 for this repo

- `/charly-internals:plugin` — before any change to the verb or its manifest.
- `/charly-internals:go` — before any change to Go code or to `schema/display.cue`.
- `/charly-check:check` — before a check is written or run.

## A compositor is one row

*Enforces: C4 (D-VERB-4).* **When:** you add a compositor, or an operation it can answer. **Do:** add a row to `compositors`
in `compositor.go`, with its `version` and its `screens`, and with `windows` and `surfaces` where the compositor can list them. A
check of what it cannot list then ends with an error that names the compositor. `clipboard` and `screenshot` run the same
tools under each compositor. No other code asks which compositor runs. **Done when:** a test has the
real answers of that compositor, from a session that ran, `clipboard` and `screenshot` were run in that session too, and the
table in `README.md` has it.

## The session is found by its sockets

*Enforces: C5 (D-LAW-5).* **When:** you change how the plugin finds the session. **Do:** keep to `/proc/net/unix`, read through
`cat` until two readings agree. The environment of a compositor names its parent's display when one runs in another, and a
socket file can be left from a session that has ended. While other programs open and close sockets, a
single reading can miss a session that runs, and a shell that reads the list without `cat` misses it far more often.
**Done when:** `TestTheSessionIsTheOneThatListens` and `TestASessionIsFoundInAListThatChanges` pass.

## The gate

Before a push, run the commands of every class the change has, in this repository's root.

| Change class | Command |
|---|---|
| `schema/display.cue` | `go test ./params -update` first: it generates `params/cue_types_gen.go` again. Then the next row |
| Go code or the schema | `go vet ./...`, `golangci-lint run ./...`, `go test -race ./...`, on a host with `podman` and `tesseract`, where no test skips |
| A `charly.yml` | `charly box validate` |

## Where things are documented

- `README.md` — what the verb does and how a check uses it.
- `schema/display.cue` — the input the verb takes.
