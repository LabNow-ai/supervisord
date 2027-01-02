# AGENTS.md

Go implementation of [supervisord](http://supervisord.org): process supervisor with XML-RPC, REST, web UI, `ctl` client, and built-in cron scheduling. User docs: `README.md`, `doc/doc-config.md`.

## Layout

The Go module (`module supervisord`) is `src/supervisord/`, not the repo root.

| Path (under `src/supervisord/`) | Content |
|---|---|
| `main.go`, `service.go`, `daemonize*.go` | CLI entry, OS service, daemon mode |
| `supervisor.go` | `Supervisor`: XML-RPC methods, reload |
| `xmlrpc.go` | HTTP/unix servers, route registration, basic auth |
| `rest-rpc.go`, `confApi.go` | `/program/`, `/supervisor/`, `/conf/` |
| `cron_api.go` | `/cron/` REST API |
| `logfs.go` | Restricted file server for `/log/<program>/` |
| `ctl.go`, `xmlrpcclient/` | `supervisord ctl ...` |
| `config/` | INI loading, `Config`, `Entry`, `%(...)s` expressions |
| `process/` | `Process` lifecycle, `Manager`, cron (`cron_manager.go`, `cron_job.go`, `cron_history.go`) |
| `logger/`, `events/`, `signals/`, `faults/`, `types/` | Support packages |

Elsewhere: `src/webgui/` (real web UI), `src/etc/` (sample config), `src/pidproxy/`, `src/supervisord.Dockerfile`, `src/.goreleaser.yml`, `.github/workflows/ci.yml`, `tool.sh` (image helpers).

## Build and test

Go version: see `go.mod`. `go.sum` is gitignored, so run `go mod tidy` first.

```bash
cd src/supervisord
go mod tidy
go test ./...                      # required; plain `go test` skips subpackages
go vet ./...
CGO_ENABLED=1 go test -race ./...  # needs gcc; run for any concurrency change
CGO_ENABLED=0 go build -tags release,nethttpomithttp2 -trimpath -ldflags "-s -w" -o supervisord

./supervisord -c ../etc/supervisord.conf          # run in foreground
./supervisord -c ../etc/supervisord.conf ctl status
```

- Run `gofmt -w` on files you touch. `assets.go` is already unformatted; leave it unless editing it.
- Cross-platform: Linux, macOS, Windows. Keep OS-specific code in `_windows.go` / `_other.go` files or behind build tags. Check with `GOOS=windows go build` and `GOOS=darwin go build`.

## Architecture

- Config files are the only persistent state. There is no database.
- `Supervisor` owns `activeConfig` (`*config.Config`) and `procMgr` (`*process.Manager`).
- `Manager` owns all `Process` objects and the cron registry. Add/remove programs only through it, so schedules stay in sync.
- Two reconfiguration paths, keep both correct:
  - `ctl reload` -> `Reload()`: swaps in a new `Config`, recreates removed/changed programs.
  - `ctl update` -> `ReloadConfig`, then per group: removed, added, changed (keep this order) via
    `RemoveProcessGroup` / `AddProcessGroup` / `RestartProcessGroupServices` (skips cron programs).
- Group membership is `Entry.Group` of each program (`GetProgramEntriesInGroup`), not the `programs`
  list, which does not name `numprocs` instances.
- HTTP servers are rebuilt on every reload, including per-program `/log/` routes.

## Invariants (do not break)

**Config concurrency**
- Access entries through `Config` / `Entry` methods; never read `entries` or `keyValues` directly in new code. Iterate over `snapshot()` inside `config`.
- `Entry.Update()` replaces settings in place. Do not mutate a loaded entry's map.
- Hold `Supervisor.lock` when changing `activeConfig` or replacing programs.
- After a reload, an unchanged `Process` may hold a different `*Entry` than `activeConfig`.

**Reload**
- Inside `Reload()`, `s.activeConfig` is already the new config. Call `RemoveProgram` only for programs deleted from the files, or changed programs disappear.

**Cron programs** (`cron=` set)
- Expressions: 5 or 6 fields (leading seconds), `@daily`, `@every 10m`. Parse with `process.ParseSchedule`.
- Defaults differ from services: `autostart=false`, `autorestart=false`, `startsecs=0`, `stopasgroup=true`. Explicit values win.
- Overlapping triggers are skipped. `cron_timeout` (seconds) stops a long run. Missed runs are not replayed.
- Bulk starts (all, `group:*`, start group) must skip cron programs.
- Neither reload nor a file-change monitor may trigger an idle cron job.
- Scheduling goes through `Process.RunScheduled()`, not `Start()`.
- Updating a job must not interrupt a run in progress.
- Restart with `Process.Restart()`: `Stop()` followed by `Start()` can be ignored while the old run ends.
- A run succeeds on exit code 0 unless `exitcodes` is set. History (20 runs) is in memory only.

**Cron API**
- `GET /cron/list`, `GET /cron/{name}/history`, `POST /cron/{name}/run`, `PUT|DELETE /cron/{name}`.
- `PUT`/`DELETE` execute arbitrary commands: require HTTP username+password and `[supervisord] cron_conf_dir`, which `[include] files` must cover.
- Jobs are stored as `cron-<name>.conf`, written atomically. Temp file names must not contain `.conf` (include patterns are unanchored). Keep input validation against INI injection.

**HTTP security**
- Wrap every new route in `newHTTPBasicAuth`. Auth is disabled when user or password is empty.
- `/log/<program>/` must expose only that program's log files, never devices or sibling files.
- A slow `/logtail/` client must never block program output (`ChanLogger` drops instead).

## Testing notes

- Add a regression test with every fix. Use `t.TempDir()` and real config files (see `loadProgram` in `process/cron_test.go`, `newCronTestSupervisor` in `cron_api_test.go`).
- Process tests spawn real `sh`/`sleep`. Poll for state with a deadline instead of fixed sleeps, and stop what you start.
- CI tests run as a non-root user; do not depend on root.

## Build, release, CI

- CI (`ci.yml`) runs on pushes to `main`, `v*` tags and PRs to `main`: Docker images, binary build + tests, goreleaser. Pushing a feature branch alone does not run it.
- goreleaser: `dynamic` (pure Go) and `static` (CGO) builds. `v*` tags create a draft release.
- UPX: Linux release binaries and the image use `--best` (NRV). Do not switch to LZMA without weighing startup time (~5x slower). Docker: `--build-arg ENABLE_UPX=false` disables it; the UPX version and checksums are pinned in the Dockerfile.
- `nethttpomithttp2` removes HTTP/2 from `net/http`. Do not add features that need it.
- Binary size matters: justify new dependencies and compare stripped size before/after.
- CI rewrites the version and `GIT_COMMIT_ID` placeholders in `version.go` with `sed`; keep their format.

## Web UI

`assets.go` picks, in order: `STATIC_DIR`, `STATIC_ZIP`, embedded `src/supervisord/webgui/`.

The embedded directory is only a placeholder; the real UI is `src/webgui/`. The Docker image sets `STATIC_DIR=/opt/supervisord/webgui`. For local UI work: `STATIC_DIR=../webgui ./supervisord ...`.

## Known issues

- The server starts with an empty configuration when the `-c` file does not exist.
- `/logtail/` returns 400 for programs whose output is captured (`stdout_capture_maxbytes`),
  and drops output for slow clients.
- Cron run history is not persisted.

## Conventions

- Keep changes focused; this code base tracks an upstream (`ochinchina/supervisord`).
- Log with `logrus` and `log.Fields{"program": name}`.
- Conventional commit subjects: `feat:`, `fix:`, `build:`, `docs:`.
- Update `doc/doc-config.md` (and `README.md` if user facing) with any config or API change.
