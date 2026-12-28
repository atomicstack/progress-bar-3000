# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A Go terminal renderer with optional completion hooks (`progress-bar-3000`) that draws gradient progress bars and optional detail rows in a terminal. The same repo also ships as a Claude Code plugin — `.claude-plugin/plugin.json` plus `skills/progress-bar-3000/SKILL.md` teach agents how to drive the binary. Changes to the CLI's flag surface or output shape usually need a matching edit in the skill.

## Common commands

The `Makefile` pins `GOCACHE` and `GOMODCACHE` to in-repo directories, so prefer it over raw `go` invocations when you want cache hits.

| make target | command |
|---|---|
| `make build` | `go build -ldflags "-X …/internal/cli.version=$(VERSION)" -o ./progress-bar-3000 .` (binary lands at repo root, not `./dist`; `VERSION` defaults to `git describe --tags --dirty --always`) |
| `make test` | `go test ./...` |
| `make vet` | `go vet ./...` |
| `make smoke` | builds, then runs `scripts/smoke.sh` (visual end-to-end check; requires a TTY) |

Single test / package: `go test ./internal/app/ -run 'TestModelViewCompact' -v`.

## Architecture

Top-down flow on every run:

1. `main.go` → `internal/cli.Execute` builds the cobra command, parses flags into `config.Config`, calls `cfg.Validate()`, and hands the config to `app.Run`.
2. `internal/app.Run` (`run.go`):
   - refuses to start unless stdout is a TTY
   - bootstraps a `progress.State` from `--total`, `--current`, `--phase-file`, etc.
   - resolves the color profile via `render.DetectProfile`
   - constructs the Bubble Tea v2 program (`charm.land/bubbletea/v2`) from `NewModel(cfg, initial)`, pinned to the resolved colour profile with `tea.WithColorProfile` so the renderer never downsamples an explicit `--color-mode`, and writing through `withEraseRows` (`erase.go`)
   - spawns a goroutine that pulls lines from an `input.Source`, parses each via `input.ParseLine`, and forwards `eventMsg`s into the program
   - the source is one of: stdin reader, stdin null-source (when stdin is an interactive TTY — Bubble Tea owns those bytes for key input), or a Unix socket listener (`--socket-path`)
3. `internal/app.Model` (`model.go`) implements `tea.Model`. `View()` returns a `tea.View` whose `Content` renders the current first-row template for each bar, then appends:
   - one fixed row per key in `--detail` (`detailRenderers` map: phase/value/label)
   - one row per active detail template (compiled at startup or when a format event is parsed)
   - no trailing newline: `View()` returns exactly the rendered rows joined by `\n`, so a frame occupies only the rows it prints and fits a 2-row tmux pane. After `program.Run()` returns, `finalizeRenderedBlock` in `run.go` rewrites the block row by row (or erases it row by row for `--clear-on-exit`). It deliberately avoids `CSI J`, which tmux treats as a full clear from the home position and scrolls the old rows into history, leaving a duplicate bar. Bubble Tea v2's renderer itself emits `CSI J` from the block's top row on every full redraw (first frame, resize) and from its last row on shutdown, so `withEraseRows` rewrites each one into a DECSC / per-row erase / DECRC sequence before it reaches the terminal. It must keep the output's `Fd()` so Bubble Tea still sees a TTY and handles resizes.
   - the `phases` token (`%{phases}`) is rendered by `render.RenderPhases`; the model keeps a lerped scroll offset (`phasesOffset`/`phasesTarget`) and the terminal width from `tea.WindowSizeMsg` for its default budget.

### Package responsibilities

- `internal/cli` — cobra wiring only. Flag → `config.Config` field mapping; no business logic.
- `internal/config` — `Config` struct + `Validate()`. owns the `DetailKey` enum, `ParseDetail`, and startup validation of both `--format` and `--detail-format` templates through `internal/format`.
- `internal/input` — input plumbing. `Source` abstracts stdin vs. socket; `ParseLine` auto-detects between three protocols by prefix: `{` → JSON, `@` → control commands (e.g. `@tick`, `@phase-name`, `@set-phases`), otherwise plain line / numeric value depending on `--input-mode`. Also reads `--phase-file` bootstrap.
- `internal/progress` — pure state: `State` with `Value`, `DisplayValue` (lerped target), `Phases`, `Label`, `Meta`. `Apply(event, now)` is the single mutation point.
- `internal/format` — `pv`-style template parser shared by the renderer and `tmux-start --format`. bar and phase widths use prefixes like `%20{bar-only}`. numeric tokens accept decimal places and optional minimum columns, e.g. `%{percent:2:7}`, `%{value:2}`, `%{rate:1}`. preserve metadata keys such as `%{meta:key}` when handling suffixes. this package has no imports from elsewhere in the project.
- `internal/render` — colour-profile detection and the bar-cell rasterisation (gradient, background style, animation tints). Decoupled from Bubble Tea.

### named bars

- `internal/app/bars.go` resolves every target in batch order before applying any events. the renderer owns a slice of bars, each with a separate `progress.State`, animation history and phase scroll offset. the display combines startup templates with global changes and per-slot overrides in `internal/app/layout.go`. a nil detail slice inherits rows and an empty slice hides them. use `%{bar}` and `%{bar-index}` for identity.
- `--complete-on NAME` chooses the sole completion owner. otherwise all active bars must finish. named runs evaluate the final batch state before acknowledging and starting the hook.
- `internal/app/order.go` tracks declaration and start sequence independently of display position. plan moves and sorts on a copy of the slot list and keep event targets attached to the original bar state. only reset-driven automatic sorting waits for the end of a batch. pin counts delimit the unpinned rows for sorting and moves. keep startup pin order identical in the renderer and tmux frame check with `config.ApplyPins`.
- `tmux-start` passes the named plans and row templates to the renderer. when membership or layout changes, `internal/cli/resize.go` verifies the tmux server, child pane and renderer PID before resizing. check the same row count at startup and on resize.

### Key invariants

- **Format vs. detail must not duplicate.** The default `--format` includes `%{phase}`; `--detail=phase` and `--detail-format 'phase: ...'` also print the phase. Pick one home or you get duplication and (with short width reserves) inline truncation. The skill recipe drops `%{phase}` from the inline format.
- **TTY requirement.** `Run` errors out if stdout isn't a TTY. Tests that exercise `View()` directly (see `internal/app/model_test.go`) avoid the TTY guard by constructing the model and calling `View()` without going through `Run`.
- **Source vs. stdin.** When stdin is an interactive TTY, the input source becomes a no-op (`NewNullSource`) because Bubble Tea claims those bytes for key handling. Drive events via `--socket-path` in that case.
- **Unix socket paths are length-limited.** macOS rejects `bind` for socket paths over about 104 bytes with `invalid argument`. Build socket paths with `mktemp -d -t pb3` under `$TMPDIR`, not under long scratchpad or project paths.
- **socket lifecycle.** socket input stays alive across client disconnects. `--on-complete` or runtime `@on-complete` / json `on_complete` registers a shell command, typically `tmux kill-pane -t <captured-pane-id>`. it fires once at actual completion; reset preserves and re-arms it. `internal/app/completion.go` owns serialized background shell processes, and `Run` waits for them before returning, so eof cannot discard cleanup. never interpolate labels/meta into a hook. sockets use mode `0600` and belong in private directories. keep temporary-directory cleanup with the caller.

## Skill / plugin coupling

`claude-code-mod/` is a separate Claude Code plugin (a mod) that drives the binary through `tmux-start` and `send` from a `progress` tool. It uses the binary in the repo root (`make build`) unless its `binary` option says otherwise. Changes to `tmux-start`'s json handles, `send`'s exit codes or the event syntax need a matching edit there; run its tests with `claude plugin test claude-code-mod`. Codex and other agents still use the skill, so keep both.

`skills/progress-bar-3000/SKILL.md` documents the CLI for agents and contains a tmux split-pane recipe. When you change a flag name, default, or output layout, update the skill in the same commit. The skill resolves the binary as `$CLAUDE_PLUGIN_ROOT/progress-bar-3000` when installed as a plugin and `./progress-bar-3000` in a repo checkout — keep both paths working.

## Testing notes

- The full suite is fast (~1s); run `go test ./...` after any change to `internal/app`, `internal/config`, `internal/cli`, or `internal/format`.
- `scripts/smoke.sh` is the manual visual check — it builds the binary, then drives several invocations and pauses between them. Use it when changing rendering, animations, or detail-row layout.
- `model_test.go` uses `stripANSI(m.View().Content)` to assert on textual content while ignoring colour escapes; follow that pattern for new render assertions.
