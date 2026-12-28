# progress-bar-3000

show progress for one job or a whole set of workers in a terminal or tmux pane. send updates from shell scripts and agents over stdin or a Unix socket.

![a full-colour progress bar advancing through fetch, build, test, and package](assets/demos/phases.png)

[quick start](#quick-start) · [try multiple bars](#try-multiple-bars) · [recent changes](#recent-changes) · [full reference](#full-reference)

## features

| feature | what you can do |
|---|---|
| [named bars](#named-bars) | give each worker its own value, total, phases, label, metadata, timer, rate and ETA. [add, reset or remove workers](#adding-removing-and-addressing-bars) while running. target updates by name or zero-based display index. |
| [sorting and pinning](#sorting-and-moving-bars) | sort by declaration order, name, newest first or oldest first. change the order live, move individual bars or [pin bars](#pinning-bars) above or below the sorted workers. |
| [phases and subphases](#sub-phases) | load text or JSON [phase files](#phase-files) or update plans live. show the active step and its child in a scrolling, highlighted [phase strip](#phase-strip). |
| [worker controls](#configuring-a-run) | share configuration between the CLI and tmux. update workers, inspect state, retry acknowledged batches and dismiss a pane safely. |
| [pipelines](#pipelines-and-validation) | validate input, preview layouts and emit plain or JSON reports without a terminal. |
| [layouts and numbers](#format-templates) | use compact rows or repeat [detail rows](#detail-rows) per bar. [change layouts live](#changing-formats-at-runtime) for all bars or a single worker. show fractional progress, set decimal places and align percentages, values and rates. choose a fixed width or follow terminal resizing. |
| [appearance](#appearance) | choose from seven fill styles, custom backgrounds, gradients, ASCII and colour modes. combine [six tint animations](#tint-animations), adjust smoothing and frame rate, and optionally clear the display on exit. |
| [input](#input-protocols) | count lines, read absolute values or mix control commands and JSON. use [`send`](#socket-mode) for acknowledged batches over a private socket. |
| [tmux](#one-call-tmux-bootstrap) | open a pane with `tmux-start`, get JSON or shell handles, and resize the pane automatically as workers join and leave. close it when all bars finish or when one designated bar finishes. |
| [hooks](#completion-hooks) | run shell commands at [startup](#startup-hook) and completion. replace the completion command live or re-arm it for another run. |
| [agents](#agent-integration) | drive the renderer with the bundled [skill](skills/progress-bar-3000/SKILL.md) or use the [Claude Code mod](claude-code-mod/README.md) for a single progress tool. |
| [CLI](#flags) | check the build version, get command help and generate completions for Bash, fish, PowerShell and zsh. |

## quick start

download a pre-built binary from [GitHub releases](https://github.com/atomicstack/progress-bar-3000/releases/latest). Go and `make` are only needed when building from source. interactive display requires a TTY on macOS or Linux. v0.11.0 also supports [non-interactive reports](#pipelines-and-validation). a truecolour terminal gives the best results.

| platform | v0.11.0 download |
|---|---|
| macos, apple silicon | [darwin arm64](https://github.com/atomicstack/progress-bar-3000/releases/download/v0.11.0/progress-bar-3000_0.11.0_darwin_arm64.tar.gz) |
| macos, intel | [darwin amd64](https://github.com/atomicstack/progress-bar-3000/releases/download/v0.11.0/progress-bar-3000_0.11.0_darwin_amd64.tar.gz) |
| linux, x86-64 | [linux amd64](https://github.com/atomicstack/progress-bar-3000/releases/download/v0.11.0/progress-bar-3000_0.11.0_linux_amd64.tar.gz) |
| linux, arm64 | [linux arm64](https://github.com/atomicstack/progress-bar-3000/releases/download/v0.11.0/progress-bar-3000_0.11.0_linux_arm64.tar.gz) |

extract the matching archive. for example, on an apple silicon mac:

```sh
mkdir -p progress-bar-3000
tar -xzf progress-bar-3000_0.11.0_darwin_arm64.tar.gz -C progress-bar-3000
cd progress-bar-3000
./progress-bar-3000 --version
./progress-bar-3000 --help
```

each archive contains the executable, readme, license, demos, example worker and phase files, agent skill/plugin files, and the claude code mod. [checksums.txt](https://github.com/atomicstack/progress-bar-3000/releases/download/v0.11.0/checksums.txt) contains sha256 hashes. from the download directory, verify the selected archive on macos:

```sh
archive=progress-bar-3000_0.11.0_darwin_arm64.tar.gz
awk -v archive="$archive" '$2 == archive' checksums.txt | shasum -a 256 -c -
```

on linux, select the matching archive name and use `sha256sum -c -` instead. macos binaries are not notarized.

a single unnamed bar fills 90% of the terminal width by default. named bars and `tmux-start` default to `--width full`. use `--width full` to fit the complete row to the viewport, or `--width N` for a fixed bar width. allow room for trailing text in your format; a dedicated `%{phases}` detail row keeps longer labels readable.

one line represents one completed step:

```sh
{
  printf 'fetching\n'; sleep 1
  printf 'building\n'; sleep 1
  printf 'done\n'
} | ./progress-bar-3000 --total 3 --detail=label
```

### try multiple bars

this example runs without tmux. the run stays at the top. resetting
`worker-a` makes it the newest worker, so it moves above `worker-b`.
the workers have different totals and share a compact row template.

```sh
printf '%s\n' \
  '@bar run @set-total 92' '@bar run @value 56' \
  '@bar worker-b @set-total 60' '@bar worker-b @value 30' \
  '@bar worker-a @reset' '@bar worker-a @set-total 85' \
  '@bar worker-a @label move' '@bar worker-a @value 10' |
  ./progress-bar-3000 --bar run --bar worker-a --bar worker-b \
    --pin-top run --bar-sort newest-first --detail-format '' \
    --format '%{bar} %p %{percent:2:7} %{label} %{value}/%{total}'
```

for a long-running job, see [pinning bars in tmux](#pinning-bars) and
[reusing workers](#a-run-with-reusable-workers).

### build from source

building from source requires Go 1.26.2 or newer and `make`.

```sh
git clone https://github.com/atomicstack/progress-bar-3000.git
cd progress-bar-3000
make build
```

`make build` stamps the binary with `git describe` output, so `--version` names the tag and commit it came from; override it with `make build VERSION=…`.

## recent changes

- **v0.11.0** adds [worker configuration](#configuring-a-run), live state queries, generation checks, retryable requests, lifecycle commands and independent tmux cleanup. [preview and validate](#pipelines-and-validation) configurations or stream a final plain or JSON report. use [new fields](#tokens), capped layouts, reduced motion and activity indicators to monitor larger jobs.

- **v0.10.0** adds [live formatting](#changing-formats-at-runtime). change the first row or detail rows with `@format` and `@detail-format` for all bars or a single worker. `@reset-format` restores the inherited layout. JSON events support multiple detail rows, and tmux resizes the pane to fit.

- **v0.9.0** adds [bar pinning](#pinning-bars). repeat `--pin-top NAME` and `--pin-bottom NAME` to keep bars in place while workers sort. change pins at runtime with `@pin-top`, `@pin-bottom` and `@unpin` or their JSON equivalents. the Claude Code mod adds `pinMain`.

- **v0.8.1** renames `age-ascending` to `newest-first` and `age-descending` to `oldest-first` for both startup and live sorting.

- **v0.8.0** adds [bar ordering](#sorting-and-moving-bars). choose declaration order, name, newest first or oldest first with `--bar-sort`. change the order while running with `@sort-bars` or move a single bar with `@move-bar NAME INDEX`. the Claude Code mod accepts `barSort`.

- **v0.7.0** adds [named bars](#named-bars) with independent phase plans, worker resets, live add/remove and automatic tmux resizing. target updates by name or index and choose which bar closes the pane with `--complete-on`. [format templates](#format-templates) now support decimal places and minimum widths for percentages, values and rates. customize tmux rows with `--format` and `--detail-format`.

- **v0.6.3:** `--version` / `-v` prints the release or commit the binary was built from. `make build` stamps it from `git describe`; plain `go build` falls back to the toolchain's vcs information.
- **v0.6.2:** the claude code mod's `progress` tool now answers a call without an `events` array with an example of the expected shape and the keys it received, so an agent that skipped the schema can correct itself in one step.
- **v0.6.1:** tmux startup validates the inherited server context and explicitly pins every operation and completion cleanup to its socket; stale or malformed context fails before splitting. clearer missing-pane errors and corrected agent guidance keep codex on the skill and prohibit guessing a server from a pane id.

- **v0.6.0:** a [claude code mod](claude-code-mod/README.md) that gives claude code one `progress` tool in place of the skill. the mod starts the tmux pane, sends each batch of events and closes the pane itself, and claude code draws nothing, so typing stays responsive. the skill is unchanged for codex and other agents.
- **v0.5.0:** composable ambient and event animations (`--tint-animation interference,edge-glow,milestone-ripple`), an `--on-start` hook, opt-in `tmux-start --clear-border-format` (the border format is no longer cleared by default), and a move to bubble tea v2 that keeps redraws and resizes from leaving duplicate bars in tmux scrollback.
- **v0.4.0:** acknowledged `send` batches, one-call `tmux-start`, full-viewport row sizing with `--width full`, descriptive socket path errors, and a streamlined agent skill.
- **v0.3.0:** startup and runtime sub-phase plans, optional combined progress/parent/child updates, a new rgb sub-phase demo, and a default bar width of 90% of terminal columns that follows resizing.
- **v0.2.0:** completion hooks through `--on-complete`, socket control, or json; automatic tmux-pane cleanup; private socket permissions; updated agent guidance.

## phases and smooth gradients

initialize the phase plan before sending progress. this illustrative stream pauses so you can watch it:

```sh
{
  printf '@set-phases fetch,build,test,package\n@set-total 4\n'
  for phase in fetch build test package; do
    printf '@phase-name %s\n' "$phase"
    sleep 1
    printf '@tick\n'
  done
} | ./progress-bar-3000 \
    --width 50 --style gradient-granular \
    --color-mode truecolor --tint-animation cycle \
    --format '%p %{percent}' --detail-format '%{phases}'
```

## sub-phases

show the active child after its parent: `fetch > build [compile] > test > package`.

![sub-phases changing independently and together with progress in a full-colour terminal](assets/demos/subphases.png)

predefine children in a json phase file (strings and objects can be mixed):

```json
["fetch", {"name":"build","subphases":["compile","link"]}, "test", "package"]
```

```sh
./progress-bar-3000 --phase-file testdata/phase-files/subphases.json \
  --phase build --socket-path /tmp/pb3.sock \
  --format '%p %{percent}' --detail-format '%{phases}'
```

or send these lines over the socket to define and select children dynamically:

```text
@phase-name build
@set-subphases compile,link
@subphase-name link
```

sub-phase selection can stand alone, or accompany progress in one json event:

```json
{"type":"value","value":2,"phase":"build","subphase":"link"}
{"type":"tick","amount":0.25,"phase":"build","subphase":"link"}
```

`phase` and `subphase` are optional on `value` and `tick`. the explicit parent overrides value-to-phase mapping for that event; otherwise the child applies to the parent selected by the new value. use `{"type":"phase","name":"build","subphase":"link"}` to select both labels without changing progress. see [socket updates](#socket-updates-and-custom-rows) for sending acknowledged events with the built-in sender.

configure another parent's children without switching the display:

```json
{"type":"set_subphases","phase":"test","subphases":["unit","integration"]}
{"type":"subphase","phase":"test","name":"integration"}
```

the first child is selected by default. each parent remembers its selection when you leave and return. replacing a child list selects its first entry; `@set-subphases` with no argument or json `"subphases":[]` clears it. these operations leave progress, totals, rate samples, and completion hooks unchanged. `@reset` keeps child plans but selects their first entries; replacing the parent plan discards its old child plans. indexes are zero-based, names are exact, and invalid selections are ignored. plans have one level of children.

## styles

choose a fill texture with `--style` and a track with `--bg-style`. colours are supported across all seven styles.

![seven real terminal bar styles advancing together](assets/demos/styles.png)

```sh
printf '20\n45\n80\n100\n' | ./progress-bar-3000 \
    --total 100 --input-mode value \
    --style gradient-shaded --bg-style shade-light
```

## tint animations

set `--tint-animation` to one effect or a comma-separated combination. the released `pulse`, `shimmer` and `cycle` modes remain available; see [composable animations](#composable-animations) for the new layers. customize gradient endpoints with `--gradient-start` and `--gradient-end`.

![pulse, shimmer, and cycle animations in a pink-to-cyan rgb gradient](assets/demos/animations.png)

```sh
{ printf '@set-total 100\n@value 68\n'; sleep 8; } | ./progress-bar-3000 \
    --color-mode truecolor --tint-animation shimmer \
    --gradient-start '#ff70d2' --gradient-end '#00d8ff'
```

### composable animations

v0.5.0 adds three effects that can run alone or together:

```sh
--tint-animation interference,edge-glow,milestone-ripple
```

[open the local animation gallery](assets/demos/animation-reel.html) after cloning this branch, or select a separate animated png below. every reel records the actual cli with `--style granular --color-mode truecolor`, preserving full rgb colour.

| selection | effect | reel |
|---|---|---|
| `interference` | continuous opposing waves of light through the fill | [interference](assets/demos/animation-interference.png) |
| `edge-glow` | a breathing halo at the fill boundary | [edge glow](assets/demos/animation-edge-glow.png) |
| `milestone-ripple` | a brief backward ripple on actual progress advances | [milestone ripple](assets/demos/animation-milestone-ripple.png) |
| `interference,edge-glow,milestone-ripple` | all three layered together | [combined reel](assets/demos/animation-combined.png) |

```sh
./progress-bar-3000 --socket-path /tmp/pb3.sock --total 100 \
    --style granular --color-mode truecolor --width full \
    --gradient-start '#ff70d2' --gradient-end '#00d8ff' \
    --tint-animation interference,edge-glow,milestone-ripple \
    --format '%p %{percent}' --detail-format '%{phases}'
```

initialize phases first using `send`, then report real work as usual. any subset is supported. list order does not matter, duplicate names are ignored, and whitespace around names is trimmed. unknown names and empty entries such as `interference,,edge-glow` are rejected. omitting the flag or passing an empty value disables tint animations. the released `pulse`, `shimmer` and `cycle` options remain available individually or in combinations.

layers render in a fixed order: cycling gradient, interference, pulse, shimmer, edge glow, then milestone ripple. animations preserve filled glyphs and percentages. the three new effects leave the unfilled track unchanged; `--color-mode none` suppresses all colour effects.

milestone ripples last up to 1.4 seconds and scale in brightness with the size of the advance. only forward value/tick/increment updates that advance the filled fraction start a ripple; duplicates, backward updates, denominator-only changes and phase/subphase changes do not. only the newest ripple is retained, and resets or replacing the parent plan clear it. interference and edge glow continue during holds. completion hooks remain immediate and can close the pane before a final ripple finishes. there are no separate `--milestone-ripple` or `--phase-transition` flags.

## socket updates and custom rows

keep the renderer alive while separate clients report completed work. labels and metadata make it easy to show what is happening.

![socket-driven progress with changing phases, labels, and an object count](assets/demos/socket.png)

start the renderer in a terminal, using a private socket directory:

```sh
sock_dir=$(mktemp -d /tmp/pb3.XXXXXX)
printf 'socket: %s/progress.sock\n' "$sock_dir"
./progress-bar-3000 --socket-path "$sock_dir/progress.sock" \
    --color-mode truecolor --format '%p %{percent}' \
    --detail-format '%{phases}' --detail-format '%{label}' \
    --detail-format 'objects: %{meta:objects} / 2400'
# after ctrl-c exits the renderer:
rmdir "$sock_dir"
```

from another terminal, use the printed socket path with the built-in sender (available since v0.4.0):

```sh
./progress-bar-3000 send --socket-path /tmp/pb3.XXXXXX/progress.sock \
    '@set-phases fetch,build,test,package' '@set-total 100' \
    '@value 40' '@phase-name build' \
    '@label compiling modules' '@meta objects=960'
```

replace the example path with the actual printed path. success is silent and exits zero only after the renderer applies the batch. missing sockets, rejected batches and missing acknowledgements exit nonzero.

send `@value` or `@tick` after work succeeds. send `@set-phases` only when initializing or replacing the plan: it resets progress. socket mode stays alive across client disconnects; press `ctrl-c` in the renderer terminal when finished.

## completion hooks

run a command when the actual value reaches or exceeds a positive total:

```sh
{ printf '@value 1\n'; sleep 1; printf '@value 2\n'; } | ./progress-bar-3000 \
    --total 2 --on-complete 'printf "all done\n" >&2'
```

set, replace or clear the user hook over either transport. for example, send `@on-complete printf done` or `{"type":"on_complete","command":"printf done"}`. a bare `@on-complete` clears it. a pane opened by `tmux-start` exits through the renderer's own lifecycle, so replacing this hook leaves automatic closure intact.

- for [named bars](#named-bars), completion covers all active bars or the selected `--complete-on` bar. a hook fires once per run. repeated 100% updates, overshooting, going backwards, and replacing a hook after it fires do not run it again.
- `@reset`, `@set-phases`, and JSON `reset` preserve the hook. they re-arm it when the target participates in completion. an empty or whitespace-only command disables it.
- setting a hook on an already completed run fires it immediately if no hook has fired yet. reducing the total can also complete a run. with no explicit total, the phase count is used.
- triggering uses the actual value, not the rounded percent or animated fill. the hook may close the pane before the smoothed fill catches up. eof, input errors, and cancellation below 100% do not trigger it.
- commands run through `/bin/sh -c`, inherit the renderer's environment and working directory, receive no stdin, and send output to stderr. labels, metadata, and format tokens are never interpolated into commands. use shell quoting for paths and arguments.
- hooks run serially without blocking redraws. normal shutdown, including `ctrl-c`, waits for queued hooks; hook failures make the eventual process exit nonzero. hooks must finish on their own: there is no timeout or cancellation of a running hook.
- input clients can configure executable shell commands. use trusted producers and a private socket directory. socket files are restricted to mode `0600`.

### startup hook

`--on-start COMMAND` runs a shell command once when the renderer starts, after its input source (including a `--socket-path` listener) is ready. it is only available as a flag: there is no control or json equivalent. a renderer started in a tmux pane inherits that pane's `TMUX_PANE`, so the hook can target its own pane, e.g. to empty its border format string:

```sh
tmux -S "${TMUX%,*,*}" split-window -d -l 2 -t "$TMUX_PANE" -P -F '#{pane_id}' \
    "exec ./progress-bar-3000 --socket-path $sock --total 3 \
        --on-start 'tmux -S \"\${TMUX%,*,*}\" set-option -p -t \"\$TMUX_PANE\" pane-border-format \"\"'"
```

the startup hook shares the serial hook queue, so it always finishes before any completion hook starts. it follows the same execution rules as completion hooks: `/bin/sh -c`, no stdin, output to stderr, and a failure makes the eventual exit nonzero without stopping the renderer.

## things to know

- the producer runs jobs and reports progress. the renderer runs any configured startup and completion hooks.
- stdin EOF ends the display at the last reported value, even if the producer failed. use socket mode to keep a partial run visible.
- feed trusted labels, phases, and metadata: terminal control sequences are not sanitized. keep sockets in a private directory.
- a bar plus one detail row needs exactly two terminal rows. avoid printing the phase in both `--format` and a detail row.
- `--clear-on-exit` removes the display; otherwise the final bar stays visible.

## agent integration

inside tmux, start a pane and send acknowledged updates.

```sh
./progress-bar-3000 tmux-start --phases build,test,review --total 3 --width full --auto-close
# use the actual socket returned above; after the build succeeds:
./progress-bar-3000 send --socket-path /tmp/pb-123456/p.sock '@value 1' '@phase-name test'
```

see [one-call tmux bootstrap](#one-call-tmux-bootstrap) for defaults and returned handles. the same helpers support [named bars](#named-bars), [pinning](#pinning-bars) and custom layouts.

[the bundled skill](skills/progress-bar-3000/SKILL.md) describes socket control, phase updates, and a dedicated tmux pane. the repository also contains a claude code plugin manifest. release archives include the ready-to-run binary; source checkouts and source-based plugin installs need `make build` before using the skill.

in claude code, [the tmux mod](claude-code-mod/README.md) can replace the skill. it gives the model one `progress` tool, then starts, updates and closes the pane itself.

## development

```sh
make build
make test
make vet
make smoke  # interactive terminal walkthrough
```

### reproduce the demos

the images are lossless animated pngs, recorded from the actual executable in pseudo-terminals with `COLORTERM=truecolor` and `--color-mode truecolor`. no 256-colour palette conversion is applied. a terminal emulator interprets the captured rgb escape sequences before the frames are rasterized.

```sh
python3 -m venv .venv
.venv/bin/pip install -r scripts/demo-requirements.txt
make build
.venv/bin/python scripts/record-demos.py
```

the recorder defaults to menlo on macos. on linux, pass `--font /path/to/monospace.ttf`. use `--only phases`, `subphases`, `styles`, `animations`, or `socket` to regenerate one original demo. use `--only animation-reel` for the three individual reels and combined reel, or `--only animation-interference` (and the other animation names) for an individual reel. recording dependencies are optional and are not needed to build or use the cli.

## license

[mit](LICENSE).

## full reference

[examples](#examples) · [named bars](#named-bars) · [flags](#flags) · [input protocols](#input-protocols) · [progress semantics](#progress-semantics) · [format templates](#format-templates) · [appearance](#appearance) · [socket mode](#socket-mode) · [tmux](#one-call-tmux-bootstrap) · [troubleshooting](#known-quirks)

## how it works

1. flags are parsed into a config and validated. bad values fail fast with a
   message naming the flag (for example `--fps must be one of 15, 30, or 60`).
2. the renderer creates one bar per `--bar` declaration, or one implicit
   `main` bar. `--total` and `--current` supply starting values. each named
   bar can have its own plan. a single bar can use `--phase-file` and `--phase`.
3. the interactive Bubble Tea display animates at `--fps`, refreshes clocks once per second and stops scheduling frames when idle.
4. a reader goroutine pulls lines from the input source (stdin or a unix
   socket), parses each into an event, and sends it to the renderer.
5. progress events update the selected bar. ordering commands move bars
   together with their progress, phase plans, metadata and animation state.
6. for each bar in display order, `View()` renders `--format`, then one row
   per `--detail` key, then each `--detail-format` template.

exit behaviour depends on the source:

| source | when the program exits |
|---|---|
| stdin pipe | at eof on stdin; the display value snaps to the final value |
| stdin is an interactive tty | never on its own (no events are read, see [Known quirks](#known-quirks)); press `ctrl-c` |
| `--socket-path` | accepts connections until `close`, interruption or automatic tmux closure |

## examples

all examples assume `./progress-bar-3000` has been built. swap in `go run .`
if you prefer.

### one line equals one completed step

```bash
printf 'build\ntest\npackage\n' | ./progress-bar-3000 --total 3
```

### numeric value mode

each line is the absolute value, not a delta:

```bash
printf '1\n2\n3\n' | ./progress-bar-3000 --total 3 --input-mode value
```

### control protocol with a phase plan

```bash
{
  printf '@set-phases build,test,package\n'
  printf '@set-total 3\n'
  printf '@phase-name build\n'
  printf '@tick\n'
  printf '@phase-name test\n'
  printf '@tick\n'
  printf '@phase-name package\n'
  printf '@tick\n'
} | ./progress-bar-3000 --style gradient-granular --bg-style shade-light --fps 30
```

### json protocol

```bash
{
  printf '{"type":"reset","total":3,"phases":["build","test","package"]}\n'
  printf '{"type":"tick","amount":1}\n'
  printf '{"type":"phase","name":"test"}\n'
  printf '{"type":"tick","amount":1}\n'
  printf '{"type":"phase","name":"package"}\n'
  printf '{"type":"tick","amount":1}\n'
} | ./progress-bar-3000 --input-mode json --detail
```

### phase file bootstrap

```bash
./progress-bar-3000 --phase-file testdata/phase-files/phases.txt --total 3
```

when `--total` is omitted, the total defaults to the number of phases in the
file.

### custom format and detail rows

```bash
{
  printf '@set-phases fetch,parse,index\n@set-total 300\n'
  printf '@phase-name fetch\n@meta host=api.example.com\n'
  printf '@value 120\n@label 120 objects fetched\n'
  printf '@phase-name parse\n@value 250\n@label parsing manifests\n'
  printf '@phase-name index\n@value 300\n@label done\n'
} | ./progress-bar-3000 \
    --width 40 \
    --format '[%{phase-index}/%{phase-count}] %p %{percent}' \
    --detail=phase,value \
    --detail-format 'label: %{label}' \
    --detail-format '%{meta:host} @ %{rate}, eta %{eta}'
```

### phase strip row

show the whole plan under the bar with the current phase highlighted. the
strip slides when the plan is wider than the terminal.

```bash
{
  printf '@set-phases fetch,resolve,compile,link,test,package,sign,upload\n@set-total 8\n'
  for p in fetch resolve compile link test package sign upload; do
    printf '@phase-name %s\n' "$p"; sleep 1; printf '@tick\n'
  done
} | ./progress-bar-3000 --format '%p %{percent}' --detail-format '%{phases}'
```

### fractional progress and a custom background

```bash
{
  printf '@set-total 1\n'
  for i in $(seq 1 20); do printf '@tick 0.05\n'; sleep 0.1; done
} | ./progress-bar-3000 --format '%p %{percent:2}' --detail-format '%{value:2}/%{total}' \
    --bg-style custom --bg-char '·' --gradient-start '#ff7a00' --gradient-end '#ffe600'
```

### erase the bar when done

```bash
printf '%s\n' a b c | ./progress-bar-3000 --total 3 --clear-on-exit
```

### socket input

see [socket updates and custom rows](#socket-updates-and-custom-rows) for a
complete example with a private socket directory and the acknowledged sender.

## configuring a run

use v0.11.0 or newer for these commands. build from source with `make build` or use the extracted release binary. the [worker example](testdata/workers.json) shows a pinned run with its own total, a reusable worker with a structured phase plan and two different layouts.

```sh
./progress-bar-3000 check --config testdata/workers.json
./progress-bar-3000 preview --config testdata/workers.json --columns 56
```

```text
run ██████████████████████████▊                   60.87%
2026-12-06 56/92 move 10/85
load › [play] [move] › save
```

the same JSON file works with the renderer and `tmux-start`. supply a `bars` array or use CLI `--bar` declarations. each entry requires a unique `name`. `defaults` supplies initial worker properties, including for bars added later. use `--total` for a shared denominator or specify `total` in individual workers. integer totals must be nonnegative. `0` uses the current number of phases and follows later plan changes. `value` and `--current` accept fractions.

| scope | fields |
|---|---|
| shared settings | `format`, `detail_format` (array), `width`, `current`, `total`, `bar_sort`, `pin_top` and `pin_bottom` (arrays), `complete_on`, `max_rows`, `hide_empty`, `stale_after`, `linger`, `strict` and the appearance flags below, using underscores |
| worker definition, `defaults`, `add_bar` or `update` | `value`, `total`, `unit`, `label`, `meta`, `phases`, `phase`, `subphase`, `phase_mode`, `format`, `detail_format` and `appearance` |
| worker appearance | `width`, `style`, `bg_style`, `bg_char`, `ascii`, `gradient_start`, `gradient_end`, `tint_animation`, `lerp`, `reduced_motion`, `indeterminate` |

explicit command-line options override matching shared file settings. the renderer applies worker defaults, then each bar’s own fields. omit fields to inherit. use `detail_format: []` to hide the detail templates. `color_mode` and `fps` are shared startup settings. the file cannot register shell hooks, choose a socket or redirect output.

### updating a worker

inside tmux, keep the handles printed by the bootstrap command. these examples use `jq`.

```sh
handles=$(./progress-bar-3000 tmux-start --config testdata/workers.json --max-rows 8)
sock=$(printf '%s\n' "$handles" | jq -r .socket)
./progress-bar-3000 status --socket-path "$sock"
./progress-bar-3000 send --socket-path "$sock" --json \
  '{"type":"update","bar":"worker-a","value":11,"total":85,"phase":"play","subphase":"move"}'
./progress-bar-3000 send --socket-path "$sock" --json \
  '{"type":"add_bar","bar":"worker-b","total":32,"label":"queue","detail_format":[]}'
```

`update` changes only supplied fields. it requires an existing target. change `phases` here to edit a plan while retaining progress, metadata, timers and ordering. selected parents and children are matched by name where possible. use `"phase_mode":"manual"` to keep a selected phase across ticks. `step` is the default value-to-phase mapping. remove a metadata key with `"meta":{"host":null}`.

for a new job on the same worker, batch the reset with its first update. resetting preserves the layout. to change the completion owner, send `@complete-on NAME` before removing the old owner. a bare `@complete-on` selects all bars.

```sh
./progress-bar-3000 send --socket-path "$sock" --bar worker-a \
  '@reset' '{"type":"update","label":"2026-12-07","total":91,"phase":"play","subphase":"move"}'
./progress-bar-3000 send --socket-path "$sock" --bar worker-a \
  '@appearance {"gradient_end":"#09ae83","reduced_motion":true}' \
  '@format %{bar} %{status} %p %{remaining} left'
```

`@appearance` replaces shared or targeted overrides. an empty object restores inheritance. `@reset-format first` or `@reset-format details` drops just one template override. a bare `@reset-format` drops both.

### inspecting and retrying updates

`status --socket-path "$sock" --json` returns the renderer PID, sort mode, completion owner and bars in display order. add `--bar NAME` for one worker. each entry includes its actual counters, total source, name, display index, generation, pin, timestamps, status, plan, selections and effective templates. the snapshot includes labels and metadata. keep the socket private.

capture the generation when assigning the job. send it back with updates for that job. a reset or removal and re-creation changes the generation. reordering leaves it unchanged.

```sh
generation=$(./progress-bar-3000 status --socket-path "$sock" --bar worker-a --json |
  jq -r '.bars[0].generation')
event=$(jq -nc --argjson gen "$generation" \
  '{type:"update",bar:"worker-a",value:12,if_generation:$gen}')
./progress-bar-3000 send --socket-path "$sock" --request-id game57-move12 "$event"
```

if an acknowledgement is lost, retry the same event lines and selectors with the same request ID. the renderer remembers the last 1,024 identified batches including application rejections. a different payload under a retained ID is rejected. IDs are limited to 128 bytes without whitespace or control characters. eviction or restart ends that protection. use `status` and reconcile absolute values if unsure. a stale generation rejects the whole batch. assign a fresh request ID for each distinct operation.

### lifecycle and display limits

- `@pause` freezes active time and `@resume` restarts it. `@finish` records success, advancing to the known total if one exists. only report success when the work has finished.
- `@fail` and `@cancel` leave the job visible. use `@reset` for the next job. automatic closure depends on successful completion of the designated owner or all active bars. `--linger 2s` keeps the final state visible briefly.
- `./progress-bar-3000 close --socket-path "$sock"` dismisses the renderer without marking work complete. use the socket returned by your own invocation. `@close` is also accepted as the last event in a batch.
- `--max-rows N` limits pane height. the renderer reserves first rows before detail rows and preserves pins where space permits. a summary counts hidden workers, including failures and stalls. hidden workers retain their indices and continue receiving events. `--hide-empty` omits blank detail rows.
- `--indeterminate` shows activity until a positive total becomes available. `--reduced-motion` disables tint, phase animation and smoothing. `--stale-after 30s` expires old estimates based on the last progress sample. label changes do not refresh that sample.

### pipelines and validation

```sh
printf 'a\nb\n' | ./progress-bar-3000 --total 2 --output json | jq '.bars[0].status'
printf '@tick\n{"message":"log"}\n' | ./progress-bar-3000 --input-mode literal --output plain
printf '@value 1.5\n' | ./progress-bar-3000 preview --total 3 --columns 48
printf '@bar worker-a @tick\n' | ./progress-bar-3000 check --config testdata/workers.json
```

`--output plain` and `--output json` print one final report at EOF, including hidden bars. `--stderr` redirects progress output. `--input-mode literal` counts every stdin line, including blank lines and lines beginning with `@` or `{`. reports and literal input use stdin only. `check` validates options and any piped events in sequence. `preview` renders the settled result. neither runs hooks or opens a socket. use `--strict` during normal rendering to reject irrelevant event fields and unknown template names. event errors in reports and checks identify the input line.

## named bars

repeat `--bar NAME[=phase,phase,...]` to stack independent bars in one
terminal or one tmux pane. each bar has its own total, value, phases,
subphases, label, metadata, timer, rate, ETA and animation state.
names are case-sensitive and unique. omit whitespace, control characters,
commas and equals signs from names.

```sh
printf '%s\n' \
  '@bar api @set-subphases compile,link' \
  '@bar api @subphase-name link' \
  '@bar web @value 1' \
  '@bar web @phase-name deploy' |
  ./progress-bar-3000 --bar api=build,test --bar web=bundle,deploy
```

all bars are peers. `main` is the default name for a single implicit bar.
it has no special sorting or completion privileges. use `--pin-top run`
for placement and `--complete-on run` for auto-close, together or separately.

the default named layout uses `--width full`, `%{bar} %p %{percent}` and
a `%{phases}` strip below each bar. bars start with the same templates. [override a single bar](#changing-formats-at-runtime) while running. use `%{bar}` for the name and `%{bar-index}` for the zero-based
index. set `--detail-format ''` for one row per bar, or repeat
`--detail-format` for additional rows. tmux templates are single-line.

### changing formats at runtime

use v0.10.0 or newer for both the sender and renderer. send these events
over stdin or a socket.

```sh
handles=$(./progress-bar-3000 tmux-start --bar run=prepare,process,review \
  --bar worker-a=load,play --pin-top run --complete-on run)
sock=$(printf '%s\n' "$handles" | jq -r .socket)

# show two decimal places on all bars
./progress-bar-3000 send --socket-path "$sock" '@format %{bar} %p %{percent:2:7}'

# give the worker a count and a single detail row
./progress-bar-3000 send --socket-path "$sock" --bar worker-a \
  '@format %{bar} %p %{value}/%{total}' '@detail-format %{phase} | %{label}'

# replace the worker's details with two rows in one update
./progress-bar-3000 send --socket-path "$sock" --json \
  '{"type":"detail_format","bar":"worker-a","templates":["%{phases}","%{rate:1} · ETA %e"]}'

# hide the worker's detail rows, then restore its inherited layout
./progress-bar-3000 send --socket-path "$sock" '@bar worker-a @detail-format'
./progress-bar-3000 send --socket-path "$sock" '@bar worker-a @reset-format'
```

- without a selector, a formatting event sets the shared layout for current
  and future bars. `@bar NAME`, `@bar-index N` and the matching `send` flags
  target one bar. use names if workers can change position.
- the first row and the list of detail templates inherit independently.
  each command replaces one of these. a bare `@detail-format` clears the
  template rows. keyed rows from `--detail` stay visible.
- a targeted `@reset-format` drops both overrides for that bar. an
  untargeted `@reset-format` restores the shared startup defaults and
  keeps individual overrides. `@reset` resets progress and keeps the layout.
  removing a bar discards its overrides.
- use one line per template. the first row must be nonempty. tmux resizes
  once for the final layout of a batch. if a template, target or resize
  fails, `send` rejects the whole batch. formatting leaves progress,
  timers, phase selections, sorting, pins and completion ownership intact.

### a run with reusable workers

this example uses one compact row per bar. only the run bar closes the
pane. set the run total before advancing it.

```sh
handles=$(./progress-bar-3000 tmux-start --bar run --bar worker \
  --complete-on run --format '%{label} %{value}/%{total}' --detail-format '')
sock=$(printf '%s\n' "$handles" | jq -r .socket)
./progress-bar-3000 send --socket-path "$sock" --bar run \
  '@label games' '@set-total 92' '@value 55'
./progress-bar-3000 send --socket-path "$sock" --bar worker \
  '@reset' '@set-total 85' '@label 2026-12-06 56/92 move' '@value 10'
```

the two rows now read

```text
games 55/92
2026-12-06 56/92 move 10/85
```

use `--bar-index 1` in place of `--bar worker` to target the second row
group. start the next game with another worker reset, total and label in
one send. each reset clears only that bar's value, label, metadata and
rate history, restarts its timer and rewinds its retained phase plan.
send `--bar run '@value 92'` when all 92 games finish.

### sorting and moving bars

use `--bar-sort` with the renderer or `tmux-start` in v0.8.1 or newer.

| mode | display order |
|---|---|
| `index` (default) | original declaration order, then creation order. removing and re-adding a name gives it a new position at the end. |
| `name` | ascending, case-sensitive text order. for numbered workers use `worker-01`, `worker-02`, …, `worker-10`. |
| `newest-first` | newest first. adding or resetting a bar moves it to the top. |
| `oldest-first` | oldest first. adding or resetting a bar moves it to the bottom. |

age starts at declaration, addition or reset. when bars start together,
the first declared bar is the oldest. ordinary progress and label updates
leave the order alone.

```sh
handles=$(./progress-bar-3000 tmux-start --bar run=load,play --bar worker-b --bar worker-a \
  --bar-sort name --complete-on run)
sock=$(printf '%s\n' "$handles" | jq -r .socket)
./progress-bar-3000 send --socket-path "$sock" '@sort-bars newest-first'
./progress-bar-3000 send --socket-path "$sock" '@sort-bars oldest-first'
./progress-bar-3000 send --socket-path "$sock" '@move-bar run 0'
./progress-bar-3000 send --socket-path "$sock" '@sort-bars index'
```

`@move-bar NAME INDEX` moves the entire bar, including its detail rows, to
a zero-based position. the other bars keep their relative order. this sets
manual order. new bars join the end of the unpinned group and resets
stay in place until the next `@sort-bars`. sorting preserves each bar's state and completion owner.

`%{bar-index}` and `--bar-index` refer to the current display position.
explicit sorts, moves and pins affect later events in the same batch. automatic
movement after `@reset`, `@set-phases` or JSON `reset` waits until the end of
the batch so an indexed worker reset and its following updates stay together.
use a name to keep targeting the same worker across batches.

### pinning bars

pinning is available in v0.9.0 and newer.
to keep the run above the workers and a summary below them, use the same
flags with the renderer or `tmux-start`.

```sh
handles=$(./progress-bar-3000 tmux-start \
  --bar run=prepare,process,review --bar worker-a --bar worker-b --bar summary \
  --pin-top run --pin-bottom summary --bar-sort newest-first --complete-on run)
sock=$(printf '%s\n' "$handles" | jq -r .socket)
./progress-bar-3000 send --socket-path "$sock" '@bar worker-a @reset'
./progress-bar-3000 send --socket-path "$sock" '@pin-top worker-b'
./progress-bar-3000 send --socket-path "$sock" '@unpin worker-b' '@sort-bars name'
```

- repeat either flag to pin several bars. each group reads from top to
  bottom in flag order. declare each name once with `--bar` and pin it at
  most once at startup. with a single implicit bar, use `--pin-top main`
  to keep it above workers added later.
- a live pin appends the bar to the requested group. pinning it to the
  same edge again leaves its position unchanged. removing a bar clears
  its pin. resets and sorts preserve pins, including the bar's detail rows.
- `@unpin NAME` returns the bar to the active sort order. in manual order
  it rejoins the unpinned rows at the edge it left. `@move-bar` requires
  both the bar and its destination to be unpinned. indices count every bar.
- pinning only affects placement. use `--complete-on` separately to
  choose which bar triggers auto-close.

### adding, removing and addressing bars

```sh
./progress-bar-3000 send --socket-path "$sock" \
  '@add-bar spare=load,play' '@bar spare @set-total 85'
./progress-bar-3000 send --socket-path "$sock" --json \
  '{"type":"set_subphases","bar":"spare","phase":"play","subphases":["open","end"]}' \
  '{"type":"value","bar":"spare","value":10,"phase":"play","subphase":"open"}'
./progress-bar-3000 send --socket-path "$sock" '@remove-bar spare'
```

- additions follow the [active order](#sorting-and-moving-bars). removal immediately frees the name and shifts later
  indices. prefer names when the set can change. a legacy single bar is
  called `main` and keeps its progress when another bar joins.
- use one selector per update. `send --bar NAME` and `send --bar-index N`
  target an entire batch. for mixed batches or stdin, prefix each event
  with `@bar NAME` or `@bar-index N`, or supply JSON `bar` or `bar_index`.
  an unqualified progress update requires exactly one active bar.
- a duplicate name, missing target or out-of-range index rejects the entire
  acknowledged batch. targets resolve in event order, even after removals.
  tmux resizes the owned pane to fit the final set. if the rows do not fit,
  the batch fails. removing all bars leaves an idle renderer ready for additions.
- `--total` sets the initial denominator for declared and subsequently added bars. otherwise each
  uses its own phase count. use targeted `@set-total` for different workloads.
  use a targeted JSON `reset` with `phases` to install a structured plan.
  `--phase` and `--phase-file` are for the single-bar invocation.
- by default the global completion hook fires once all active bars have
  finished successfully. `--complete-on NAME` makes just that bar control
  the hook and tmux auto-close. reassign it with `@complete-on` before removing it.
  only resetting the designated bar re-arms its hook. named batches check
  completion after the final event and acknowledge before starting the hook.

## flags

run `./progress-bar-3000 --help` (`-h`) for the renderer flags or
`./progress-bar-3000 help COMMAND` for a subcommand. `--version` (`-v`)
prints the build version. see [send](#socket-mode) and [tmux-start](#one-call-tmux-bootstrap)
for their flags.

generate shell completions with `./progress-bar-3000 completion SHELL`.
choose `bash`, `fish`, `powershell` or `zsh`. run
`./progress-bar-3000 completion zsh --help` for zsh setup instructions.

### progress bootstrap

| flag | default | description |
|---|---|---|
| `--total N` | `0` | denominator. if `0` and a phase plan exists, both the bar and percent fall back to the phase count (see [Progress semantics](#progress-semantics)). |
| `--current N` | `0` | starting value, including fractions. |
| `--config FILE` | none | [shared and per-bar settings](#configuring-a-run) in JSON. |
| `--bar NAME[=a,b]` | single `main` | repeat for [named bars](#named-bars) in declaration order. |
| `--bar-sort MODE` | `index` | [order bars](#sorting-and-moving-bars) by `index`, `name`, `newest-first` or `oldest-first`. |
| `--pin-top NAME`, `--pin-bottom NAME` | none | [pin bars](#pinning-bars) above or below the sorted rows (repeatable). |
| `--complete-on NAME` | all bars | select one bar to trigger completion. |
| `--phase-file PATH` | | load the phase plan from a file before any events arrive. see [Phase files](#phase-files). |
| `--phase NAME` | | select the starting phase by name. only meaningful together with `--phase-file`. |

### input

| flag | default | description |
|---|---|---|
| `--input-mode MODE` | `auto` | `auto`, `lines`, `value`, `json`, `control` or `literal`. `literal` counts every stdin line. `value` parses plain numbers. see [Input protocols](#input-protocols). |
| `--strict` | `false` | check field names, allowed event fields and templates. |
| `--output MODE` | `tty` | terminal display or final `plain` or `json` report. |
| `--stderr` | `false` | direct output to stderr. |
| `--socket-path /ABS/PATH.sock` | | listen on a unix domain socket instead of reading stdin. must be absolute and must not already exist. |
| `--on-complete COMMAND` | empty | run a shell command once at actual 100%; see [completion hooks](#completion-hooks). |
| `--on-start COMMAND` | empty | run a shell command once when the renderer starts; see [startup hook](#startup-hook). |

### layout and text

| flag | default | description |
|---|---|---|
| `--format TEMPLATE` | `%p %{percent} %{phase}` | first row per bar. named bars default to `%{bar} %p %{percent}`. see [Format templates](#format-templates). |
| `--width N` / `--width full` | `0` (automatic), `full` for named bars | automatic uses 90% of terminal columns for the bar, with a minimum of one. `full` reserves surrounding text, divides remaining columns between unprefixed bars on each template row, and clips overflow to the viewport. both follow resizing; a positive number stays fixed. template width prefixes take precedence. |
| `--detail[=KEYS]` | | extra rows below the bar: a comma-separated list of `phase`, `value`, `label`, or `all`. a bare `--detail` means `all`. note the `=`: `--detail phase` does not work because the flag takes an optional value. |
| `--detail-format TEMPLATE` | | repeat for extra template rows after the keyed `--detail` rows. named bars show a phase strip by default. pass `--detail-format ''` for compact rows. |
| `--clear-on-exit` | `false` | erase the bar and detail rows when the program exits instead of leaving them on screen. |

### appearance

| flag | default | description |
|---|---|---|
| `--style STYLE` | `gradient-granular` | fill glyphs: `plain`, `block`, `granular`, `shaded`, `gradient-block`, `gradient-granular`, `gradient-shaded`. |
| `--bg-style STYLE` | `space` | track behind the unfilled portion: `none`, `space`, `ascii`, `shade-light`, `shade-medium`, `shade-dark`, `custom`. |
| `--bg-char RUNE` | | exactly one rune. required when `--bg-style custom`. |
| `--color-mode MODE` | `auto` | `auto`, `truecolor`, `256`, `16`, `none`. `auto` detects the terminal's profile via charm's colorprofile. |
| `--gradient-start HEX` | `#ffffff` | colour of the leftmost cell. six hex digits, `#` optional. |
| `--gradient-end HEX` | `#0087ff` | colour of the rightmost cell. |
| `--tint-animation LIST` | | comma-separated `pulse`, `shimmer`, `cycle`, `interference`, `edge-glow`, `milestone-ripple`; any combination, duplicates ignored, fixed rendering order. omit for no tint animation. |
| `--ascii` | `false` | force ascii glyphs: the fill becomes `=` with no partial cells whatever `--style` says, and any non-ascii track glyph (the shade styles, or a non-ascii `--bg-char`) becomes `.`. colour is unaffected; add `--color-mode none` for a plain-text bar. |

### motion

| flag | default | description |
|---|---|---|
| `--fps N` | `60` | redraw rate. must be `15`, `30`, or `60`. animations are wall-clock based so they run at the same speed regardless of fps. |
| `--lerp F` | `0.18` | smoothing factor, `0 < F <= 1`. each frame the displayed value moves this fraction of the way toward the true value. `1` disables smoothing. |

## input protocols

input is line-oriented. blank lines are ignored outside literal mode. malformed stdin stops the renderer. raw socket errors stay with that producer. an invalid
[`send` batch](#socket-mode) is rejected as a unit. the renderer keeps
listening and the sender reports the error.

### auto-detection

outside `--input-mode literal`, the first character of each trimmed line chooses the protocol.

| first character | treated as |
|---|---|
| `{` | json event |
| `@` | control command |
| anything else | a numeric value if `--input-mode value`, otherwise one tick |

so you can mix `@phase-name` lines into a plain-line stream, or send json
into a renderer started without `--input-mode json`. the `lines`, `json`, and
`control` modes exist for readability and behave the same as `auto`.

### plain line mode

every non-empty line that is not json or a control command advances the value
by one and becomes the label, so `%{label}` and the `label` detail row show
the most recent line.

```bash
some_tool --verbose | ./progress-bar-3000 --total 120
```

this mode exits at eof, which pipes deliver whether or not the producer
succeeded. do not rely on it to signal success.

### value mode

with `--input-mode value`, every non-json, non-control line is parsed as a
float and becomes the absolute value. useful when the producer already knows
its running total (bytes, rows, items).

```bash
some_job --emit-progress | ./progress-bar-3000 --total 1000000 --input-mode value
```

### control protocol

lines starting with `@`. the command name runs to the first whitespace; the
rest of the line is the argument. amounts may be fractional.

| command | argument | effect |
|---|---|---|
| `@tick [amount]` | optional float | add `amount` to the value. omitted or zero means `1`. |
| `@inc <amount>` | required float | add the exact amount, including zero. |
| `@value <n>` | float | set the absolute value. |
| `@set-total <n>` | integer | change the denominator. does not touch the value. |
| `@phase <index>` | integer, 0-based | select a phase by index. out-of-range indexes are ignored. |
| `@phase-name <name>` | text | select a phase by exact name. unknown names are ignored. |
| `@set-subphases a,b` | comma list, optional | replace the current parent’s child list, selecting the first; no argument clears it. progress is unchanged. |
| `@subphase <index>` | integer, 0-based | select a child of the current parent. invalid indexes are ignored. |
| `@subphase-name <name>` | text | select a child by exact name. unknown names are ignored. |
| `@label <text>` | text | set the free-form label shown by `%{label}` and the `label` detail row. |
| `@meta key=value` | `key=value` | merge one key into the meta map, read back with `%{meta:key}`. repeat to set several keys; later values overwrite earlier ones with the same key. |
| `@set-phases a,b,c` | comma list | replace the phase plan **and reset** progress: value goes to 0, label and meta are cleared, rate samples are dropped. total is kept. an empty list keeps the existing plan but still resets. |
| `@reset` | none | reset progress as above without changing the phase plan or total; re-arm the completion hook if this bar controls completion. |
| `@on-complete <command>` | shell command, optional | replace the completion hook; no command clears it. |
| `@format TEMPLATE` | nonempty template | [replace the first row](#changing-formats-at-runtime) globally or on the selected bar. |
| `@detail-format [TEMPLATE]` | optional template | replace the detail templates with one row, or clear them when omitted. |
| `@reset-format [PART]` | `first`, `details` or both when omitted | restore shared defaults or remove targeted overrides. |
| `@appearance JSON` | object | replace [appearance overrides](#configuring-a-run). |
| `@pause`, `@resume` | none | pause or resume the active clock. |
| `@finish`, `@fail`, `@cancel` | none | record the worker’s outcome. |
| `@complete-on [NAME]` | optional owner | select a completion owner or restore all-bars completion. |
| `@close` | last event | exit the renderer. |
| `@add-bar NAME[=a,b]` | unique name and optional plan | insert a fresh bar at zero in the active order. |
| `@sort-bars MODE` | `index`, `name`, `newest-first`, `oldest-first` | sort unpinned bars now and keep that order active. |
| `@move-bar NAME INDEX` | name and zero-based destination | move an unpinned bar and switch to manual order. |
| `@pin-top NAME`, `@pin-bottom NAME` | name | [pin a bar](#pinning-bars) above or below the sorted bars. |
| `@unpin NAME` | name | return a bar to the active order. |
| `@remove-bar NAME` | name | discard that bar and its state. |
| `@bar NAME EVENT`, `@bar-index N EVENT` | selector and event | route a progress or formatting event, e.g. `@bar api @reset`. |

`@set-phases` preserves an explicit total. without one, the number of phases
is the effective total. use `@set-total` when the work count differs.

### json protocol

one JSON object per line. use `update` to set counters and a label together. `value` requires an explicit number. in compatibility mode some legacy events ignore unrelated fields. use `--strict` or `check` to flag those mistakes.
`subphase` requires either `name` or `index`; `set_subphases` requires an array.
progress and formatting events accept either `bar` (name) or `bar_index` (zero-based).
`on_complete` is global and takes neither selector.

| `type` | fields | effect |
|---|---|---|
| `format` | `template` | replace the first row, e.g. `{"type":"format","template":"%p %{percent:2}"}`. |
| `detail_format` | `template` or `templates` | replace the detail rows with a string or an array of strings. use `""` or `[]` to clear. |
| `reset_format` | optional `part` and selector | [reset the layout](#changing-formats-at-runtime), e.g. `{"type":"reset_format","bar":"worker-a"}`. |
| `add_bar` | `bar` and optional [worker fields](#configuring-a-run) | create a worker. |
| `update` | one or more worker fields | patch an existing worker, optionally guarded by `if_generation`. |
| `appearance` | `appearance` object | change visual settings. |
| `pause`, `resume`, `finish`, `fail`, `cancel` | optional selector | change lifecycle state. |
| `complete_on` | optional `name` | select a completion owner or restore all-bars completion. |
| `close` | none | exit without completing. |
| `sort_bars` | `by` (string) | change the active order, e.g. `{"type":"sort_bars","by":"name"}`. |
| `move_bar` | `bar` and `index` | move a bar, e.g. `{"type":"move_bar","bar":"run","index":0}`. |
| `pin_top`, `pin_bottom`, `unpin` | `bar` | change a pin by name, e.g. `{"type":"pin_top","bar":"run"}`. |
| `remove_bar` | `bar` | remove a bar by name. |
| `tick` | `amount` (float, `0` or absent means `1`), optional `label`, `phase`, `subphase` (strings) | add `amount` to the value and, if `label` is non-empty, set the label. |
| `increment` | required `amount` (float), optional `label` (string) | add the exact amount, including zero, and set the label if non-empty. e.g. `{"type":"increment","amount":0.5,"label":"loading"}`. |
| `value` | `value` (float), optional `phase`, `subphase` (strings) | set the absolute value. |
| `set_total` | `total` (int) | change the denominator. |
| `phase` | `name` (string) or `index` (int, 0-based), optional `subphase` (string) | select a phase. `name` wins when both are present. a `phases` array on this event is rejected; use `reset` to change the plan. |
| `set_subphases` | `subphases` (required string array), `phase` (optional parent name) | replace a child plan; `[]` clears it. omitted parent targets the current phase. |
| `subphase` | `name` (string) or `index` (int, 0-based), `phase` (optional parent name) | select a child without changing progress or the current parent. `name` wins; invalid selections are ignored. |
| `label` | `label` (string) | set the label. |
| `meta` | `meta` (object of string to string) | merge keys into the meta map. |
| `reset` | `total` (int, optional), `phases` (array of strings or phase objects, optional) | reset progress. a positive `total` replaces the total; a present `phases` array replaces the plan; an absent `phases` keeps it. |
| `on_complete` | `command` (string) | replace the completion hook; an empty command clears it. |

note the underscore in `set_total` and `on_complete`. the control equivalent uses a hyphen.

```bash
printf '{"type":"reset","total":4,"phases":["a","b","c","d"]}\n{"type":"meta","meta":{"host":"db1"}}\n{"type":"tick"}\n' \
  | ./progress-bar-3000 --input-mode json --detail-format 'on %{meta:host}'
```

### phase files

`--phase-file` accepts either format:

- **plain text**: one phase name per line, blank lines ignored
  (`testdata/phase-files/phases.txt`).
- **json array of strings or objects** when the extension is `.json`. an object has `name` and optional `subphases` (an array of nonempty strings). unknown object fields and deeper nesting are rejected. flat arrays remain supported (`testdata/phase-files/phases.json`); see `testdata/phase-files/subphases.json` for children. json `reset` accepts the same plan format.

with a zero or omitted total, the effective total follows the number of parent phases as the plan changes. children never add steps.

## progress semantics

**total and percent.** the effective total is `--total` (or `@set-total`)
when it is positive, otherwise the number of phases in the plan, otherwise
`0`. the bar fill, `%{percent}`, `%{total}`, `%{eta}`, and the `value` detail
row all use the effective total, so a run driven purely by a phase plan
works without an explicit total. with an effective total of `0` the bar
stays empty and the percent reads `0%`.

**value to phase mapping.** in the default `step` mode, when the value changes (tick, inc, or value), the
current phase follows the whole part of the value. values 0 and 1 map to
the first phase, 2 maps to the second, and so on up to the last phase.
to highlight the next phase immediately after a step finishes, send its
name after the progress update. an explicit `@phase`/`@phase-name` overrides the mapping until the
next value change. json `value` and `tick` can include optional `phase` and `subphase` strings to update those labels atomically with progress. json `phase` accepts an optional `subphase` too. invalid explicit parents leave the automatic progress mapping in effect and skip the child selection.

**phase index in templates.** `%{phase-index}` is 1-based for display;
`@phase` takes a 0-based index.

**reset.** `@reset`, `@set-phases`, and json `reset` zero the value, clear
the label and meta map, drop rate samples, and restart the `%{timer}` clock.
the display value snaps to 0 immediately rather than animating down.

**rate and ETA.** the renderer keeps the last 8 value samples with
timestamps. `%{rate}` is the slope between the oldest and newest retained
sample. `%{eta}` divides remaining work by the rate. completed work shows zero time. an unavailable estimate shows `—` or `-` in ASCII. `--stale-after` also expires rate and ETA after a pause in progress. without a cutoff the last sample remains in use.

**smoothing.** value events update the target immediately, and each frame
the displayed fill moves `--lerp` of the remaining gap. the percent text and
detail rows always show the true value; only the bar glyphs lag.

## format templates

`--format` and every `--detail-format` use the same `pv`-style grammar.

### grammar

| syntax | meaning |
|---|---|
| `%{name}` | insert the token `name`. |
| `%{percent:2}`, `%{value:2}`, `%{rate:1}` | round to the specified number of decimal places (0–15), keeping trailing zeros. |
| `%{percent:2:7}` | the second number sets a minimum width (0–1024 columns) for `percent`, `value`, or `rate`. left padding includes room for the `%` or `/s` suffix. longer numbers expand to fit. |
| `%20{name}` | insert the token with an explicit width. bar and phase-strip tokens honour the width. |
| `%p`, `%t`, `%e` | single-letter aliases for `progress`, `timer`, `eta`. |
| `%%` | a literal `%`. |
| anything else | copied through verbatim. |

a `%` followed by anything other than `{`, a digit, `%`, or a known alias is
an error, as is an unterminated `%{`. startup templates are validated before the first frame.
[live changes](#changing-formats-at-runtime) are validated before the batch applies.

### tokens

| token | renders as |
|---|---|
| `%p`, `%{progress}`, `%{bar-only}` | the bar. width comes from the prefix, then a positive `--width`, otherwise 90% of terminal columns. `--width full` instead fits bars and surrounding text within each template row. before terminal dimensions arrive, assumes 80 columns (a 72-column automatic bar). with numeric widths, surrounding text is additional. |
| `%{percent}` | percentage including the `%` sign. defaults to whole numbers. `%{percent:2}` shows `33.33%` at one third and `50.00%` at halfway. |
| `%{phase}` | current phase with its active child, e.g. `build [link]`; empty if no plan. |
| `%{subphase}` | active child name without brackets; empty if the current parent has no children. |
| `%{phase-index}` | current phase number, 1-based. |
| `%{phase-count}` | number of phases in the plan. |
| `%{label}` | the last `@label` text. |
| `%{bar}`, `%{bar-index}` | current bar name and zero-based position in display order. |
| `%{value}` | current value, rounded to an integer by default. `%{value:2}` shows `1.25` for `@value 1.25`. |
| `%{total}` | the effective total (see [Progress semantics](#progress-semantics)). |
| `%{rate}` | units per second, two decimals by default, with a `/s` suffix. `%{rate:1}` shows e.g. `12.3/s`. |
| `%e`, `%{eta}` | estimated time remaining as a go duration, for example `1m12s`. |
| `%t`, `%{timer}` | elapsed time since the renderer started or the last reset, truncated to whole seconds, for example `1m5s`. |
| `%{phases}` | the whole phase plan as a strip with the current phase highlighted. see [Phase strip](#phase-strip). |
| `%{meta:KEY}` | the value of `KEY` from `@meta`, or empty. |
| `%{remaining}`, `%{remaining:2:7}` | work left, with the same precision and width options as `value`. |
| `%{status}`, `%{unit}` | lifecycle state and unit name. |
| `%{timer:clock}`, `%{eta:short}`, `%{idle}` | elapsed active time, estimate and time since last update. all three accept `:short` or `:clock`. |
| `%{rate:bytes}`, `%{rate:items}` | IEC bytes or items per second. |
| `%{bar:run:value}`, `%{bar:run:total}` | current rounded value and total of the worker named `run`. |
| `%{sum:value}`, `%{sum:total}` | sum across workers with the same unit, including hidden workers. assign distinct units to unrelated counters. |
| `%{count:done}` | count all bars in one state. also accepts `running`, `paused`, `failed` or `cancelled`. |
| `%12{label}`, `%12{bar:right}` | align and shorten text by terminal columns. `bar`, `label`, `phase`, `subphase`, `status` and `unit` accept `left`, `center` or `right`. `%12{meta:key}` aligns left. |
| unknown `%{name}` | empty in compatibility mode, rejected by `--strict`. |

### examples

```bash
--format '%p %{percent}'                                  # bar and percent only
--format '%p %{percent:2}' --detail-format '%{value:2}/%{total}'
--format '%p %{percent:2:7} %{rate:1:8}'                 # align both numbers
--format '%{phase} %30{progress} %{value}/%{total}'       # fixed 30-column bar
--format '[%{phase-index}/%{phase-count}] %p %{percent}'  # step counter prefix
--format '%p %{percent} %%'                               # literal percent sign after the number
```

with `--width full`, `%{percent:2:7}` reserves enough space for `100.00%`
so the bar stays the same length as the percentage grows. for example,
`[%{percent:2:7}]` displays `[  5.00%]`, `[ 50.00%]`, then `[100.00%]`.

precision applies to each token independently. it only changes the text.
the bar and completion hooks still use the underlying progress, even if
rounding displays `100.00%` just before the work finishes.

the default format includes `%{phase}`. if you also enable `--detail=phase`,
the phase is printed twice. pick one home for it.

### phase strip

`%{phases}` renders every phase in the plan on one line, joined by ` › `
(` > ` under `--ascii`). the active child, if any, appears as ` [child]` immediately after the current parent and shares its highlight and scrolling budget. other parents show only their names. only the current phase is highlighted: it is drawn
bold in the `--gradient-end` colour with a slow saturation pulse. completed
and pending phases are both dimmed. with `--color-mode none` the current
phase is wrapped in `[brackets]` instead, followed by a separate child bracket when present: `[build] [link]`. the token renders nothing when no
phase plan is loaded, so it only earns its place when the phase names are
known up front via `--phase-file`, `@set-phases`, or a json `reset`.

```text
build › test › package › sign › upload
 dim    dim   highlight   dim    dim
```

the strip has a column budget: the width prefix if you give one
(`%60{phases}`), otherwise the terminal width. when the plan is wider than
the budget, a window slides along the strip so the current phase and a
little context on either side stay visible, with `…` marking a clipped
edge. the window's position eases toward its target using `--lerp`, and on a
phase change the highlight crossfades from the old phase to the new one over
about 300 ms. the output is padded to the budget so rows below it do not
jitter.

put it on its own row so the width budget is not shared with other tokens:

```bash
./progress-bar-3000 --phase-file phases.txt --format '%p %{percent}' --detail-format '%{phases}'
```

details worth knowing:

- separators are drawn dim, like the non-current phases.
- wide characters in phase names are measured with their real cell width, so
  cjk or emoji names line up; a wide glyph split by the ellipsis is blanked
  rather than half-drawn.
- if you use `%{phases}` more than once, all copies share one scroll
  position, driven by the width prefix of the first occurrence.
- the saturation pulse runs independently of `--tint-animation` unless `--reduced-motion` is enabled. with a
  fully saturated `--gradient-end` such as the default blue, only the
  desaturating half of the pulse is visible.

## detail rows

rows appear below the bar in this order:

1. keyed rows from `--detail`, always in the fixed order `phase`, `value`,
   `label` regardless of how you list them. each is a fixed
   `key: value` line (`phase: test`, `value: 3/5`, `label: linking`).
2. one row per `--detail-format`, in the order given on the command line.

```bash
./progress-bar-3000 --detail=value,phase --detail-format 'eta %{eta}' --detail-format '%{label}'
# row 1: bar
# row 2: phase: ...
# row 3: value: N/M
# row 4: eta ...
# row 5: <label>
```

every row is redrawn on every frame, so detail rows reflect the state as it
changes. a frame occupies exactly the rows it prints, so a bar plus one
detail row fits a 2-row tmux pane. if the pane is shorter than the frame,
bubble tea drops rows from the top, so the bar disappears first; size the
pane to the number of rows you print.

## appearance

### styles

| `--style` | filled cell | partial cell | gradient |
|---|---|---|---|
| `plain` | `=` | none | no |
| `block` | `█` | none | no |
| `granular` | `█` | `▏▎▍▌▋▊▉` (eighths) | no |
| `shaded` | `█` | `░▒▓` | no |
| `gradient-block` | `█` | none | yes |
| `gradient-granular` | `█` | eighths | yes |
| `gradient-shaded` | `█` | `░▒▓` | yes |

filled cells are coloured along the gradient from `--gradient-start` to
`--gradient-end` in all styles when colour is enabled. the `gradient-*`
names are kept for clarity and for the smoke script; the colouring code path
is shared.

### backgrounds

| `--bg-style` | track glyph | coloured track |
|---|---|---|
| `none` | space | no |
| `space` | space | yes (dimmed gradient behind the space) |
| `ascii` | `.` | yes |
| `shade-light` | `░` | yes |
| `shade-medium` | `▒` | yes |
| `shade-dark` | `▓` | yes |
| `custom` | `--bg-char` | yes |

the track colour is the gradient colour for that column scaled to 18%
brightness, with the glyph drawn in a slightly lighter tint of the same
colour.

### colour modes

`auto` maps the detected terminal profile to `truecolor`, `256`, `16` or
`none`. force a mode with `--color-mode` if a multiplexer or recorder
misreports its capabilities. `none` disables colour. the renderer still
uses terminal control sequences to redraw rows.

### tint animations

ambient animations use wall-clock time and event effects use elapsed time since their triggering event, so pacing is independent of `--fps`.

| `--tint-animation` | effect |
|---|---|
| `pulse` | the whole fill brightens and dims on a 2.5 s cycle, returning exactly to the base colour at the trough. |
| `shimmer` | a soft bright band sweeps left to right across both fill and track every 2.8 s, entering and leaving off the edges. |
| `cycle` | the gradient slides along the bar on a 4 s loop, folded as start→end→start so there is no visible seam. |
| `interference` | opposing waves create moving intersections of light. |
| `edge-glow` | a localized halo expands and contracts at the fill boundary every 2.8 s. |
| `milestone-ripple` | a backward ripple after an actual progress advance; fades out within 1.4 s. |

use a comma-separated list to layer effects. see [composable animations](#composable-animations) for granular demos and the combined reel.

## socket mode

`--socket-path` replaces stdin with a unix domain socket listener. the path must be absolute and must not exist at startup. sockets use mode `0600`; put them in a unique private `0700` directory, for example `mktemp -d /tmp/pb3.XXXXXX`. the renderer removes the socket on clean shutdown; the caller owns the directory.

keep paths short: macos permits 103 path bytes and linux 107, reserving a terminator in their 104/108-byte `sun_path` fields. deep scratchpad paths and macos `$TMPDIR` can exceed this. path validation reports the actual byte count and platform limit before binding, with a hint to use a shorter directory. `tmux-start` creates a short private directory automatically.

socket mode stays alive across disconnects. up to 32 simultaneous readers share one serialized stream of complete batches. raw newline-delimited clients keep per-connection ordering. use [status and request IDs](#inspecting-and-retrying-updates) to recover from communication errors. use the built-in sender for acknowledged delivery:

```sh
./progress-bar-3000 send --socket-path "$sock" '@value 1' '@phase-name test'
printf '@value 2\n@phase-name review\n' | ./progress-bar-3000 send --socket-path "$sock"
./progress-bar-3000 send --socket-path "$sock" --json '{"type":"value","value":2,"phase":"review","subphase":"docs"}'
```

use a sender and renderer that both include these helpers (v0.4.0 or newer). `send` reads one event per argument, or newline-delimited stdin if none are supplied. it validates the whole batch before applying events. the renderer acknowledges after applying the batch, before starting completion hooks that might close the pane. unknown phase/subphase names retain their existing ignored-selection behaviour.

| sender flag | default | description |
|---|---|---|
| `--socket-path PATH` | required | renderer socket |
| `--bar NAME`, `--bar-index N` | none | target each event by name or zero-based display index. |
| `--json` | `false` | require each event to be a json object |
| `--timeout DURATION` | `3s` | maximum connect, send and acknowledgement duration |

success is silent. missing/refused sockets, malformed or rejected requests, and missing/invalid acknowledgements exit nonzero. an acknowledgement confirms state application, not pixel rendering or hook success. after a lost acknowledgement, a batch may already have applied: do not blindly retry increments or other non-idempotent events. inspect state/display before recovering.

### acknowledgement wire format

custom clients can send one newline-terminated envelope per connection:

```json
{"protocol":"progress-bar-3000/send-v1","events":["@value 1","@phase-name test"]}
```

successful response:

```json
{"protocol":"progress-bar-3000/send-v1","ok":true,"count":2}
```

a rejection returns `ok:false`, `count:0`, and an `error` string. batches are limited to 256 events and 1 mib of encoded request data. the built-in sender limits acknowledgements to 64 KiB. an optional `request_id` string enables replay detection. a query uses `{"protocol":"progress-bar-3000/status-v1","bar":"run"}` with an optional bar. successful replies include a `status` snapshot. the status client accepts up to 16 MiB. raw clients receive no application acknowledgement; the skill retains a legacy fallback in its appendix.

### one-call tmux bootstrap

from the agent's tmux pane:

```sh
./progress-bar-3000 tmux-start --phases build,test,review --total 3 --width full --auto-close
```

the command prints json handles: `pane`, `socket`, `pid`, and `window`. retain the actual values for subsequent `send` calls. `--output shell` emits safely quoted `PB_PANE`, `PB_SOCK`, `PB_PID`, and `PB_WINDOW` assignments instead; shell variables do not persist across independent agent tool calls.

| bootstrap flag | default | description |
|---|---|---|
| `--phases a,b,c` | optional with a file or named bars | nonempty comma-separated phase names |
| `--phase-file FILE`, `--phase NAME` | none | load a single plan and optionally select its initial phase |
| `--config FILE`, `--current N` | none, 0 | load [worker settings](#configuring-a-run) or set starting progress |
| `--max-rows N`, `--hide-empty` | unlimited, false | bound the viewport and hide empty detail rows |
| `--stale-after D`, `--linger D` | 0, 0 | expire idle estimates or delay automatic closure |
| `--bar NAME[=a,b]` | single `main` | repeat for [named bars](#named-bars) instead of `--phases` |
| `--bar-sort MODE` | `index` | [order bars](#sorting-and-moving-bars) by `index`, `name`, `newest-first` or `oldest-first` |
| `--pin-top NAME`, `--pin-bottom NAME` | none | [pin bars](#pinning-bars) above or below the sorted rows (repeatable). |
| `--complete-on NAME` | all bars | select the bar that closes the pane |
| `--total N` | phase count | positive work total |
| `--width WIDTH` | `full` | full viewport row, automatic `0`, or positive columns |
| `--format TEMPLATE` | `%p %{percent}` | single-line [first row](#format-templates) per bar. named bars also show `%{bar}` by default. |
| `--detail-format TEMPLATE` | `%{phases}` | repeat for extra rows per bar. pass an empty string for one row per bar. |
| `--auto-close` | `true` | remove the private socket directory and exact pane at completion; use `--auto-close=false` to manage cleanup yourself |
| `--clear-border-format` | `false` | set the new pane's `pane-border-format` to an empty string; the border line itself remains |
| `--output FORMAT` | `json` | `json` or `shell` |
| `--timeout DURATION` | `10s` | maximum startup time |

use this starting layout for two decimal places and a stable percentage width.

```sh
./progress-bar-3000 tmux-start --phases build,test,review --format '%p %{percent:2:7}'
```

bootstrap requires `TMUX` and the agent's own `TMUX_PANE`. it validates the inherited server PID and uses the socket from `TMUX` with `-S` for every tmux operation, including cleanup. malformed context or a replacement server fails before splitting. pane IDs are local to each server.

`tmux-start` splits below the calling pane and verifies that the new pane belongs to the same window. initial height accounts for individual templates and the configured row limit. appearance, colour, background, animation, FPS, smoothing, `--indeterminate` and `--reduced-motion` flags also work here. adding or removing bars and [changing detail rows](#changing-formats-at-runtime) resize the same pane to the sum of all bar heights. the defaults are `gradient-granular`, cycling tint and a `%{phases}` detail row per bar. `--clear-border-format` clears the new pane's border text and leaves the border line in place.

if the parent pane is missing, the agent may have inherited stale tmux variables after a pane closed or the server restarted. tmux can return an empty window id with exit zero; older binaries report `tmux returned an invalid parent window id ""`. refresh both `TMUX` and `TMUX_PANE` from the intended live pane in the agent/tool host's environment before retrying. do not substitute an arbitrary active pane. the [skill's recovery instructions](skills/progress-bar-3000/SKILL.md#stale-tmux-environment) include read-only diagnostic commands.

the bootstrap validates settings before splitting and rolls back its own resources on startup failure. each worker can have a different height. the renderer acknowledges the final batch before exiting and removing its socket. it sets `remain-on-exit` off on the owned pane and closes automatically on successful completion unless you pass `--auto-close=false`. use `close --socket-path "$sock"` for manual dismissal. user completion hooks are independent of pane cleanup. the [agent skill](skills/progress-bar-3000/SKILL.md) describes how to track and verify ownership.

## claude code plugin

the repo root is a Claude Code plugin. the skill uses
`$CLAUDE_PLUGIN_ROOT/progress-bar-3000` in an installed plugin or
`./progress-bar-3000` in a checkout. release archives include the executable.
for source installations, build it first.

```bash
make build                                # in a checkout
make -C "$CLAUDE_PLUGIN_ROOT" build       # in an installed plugin
```

the skill triggers on requests like "show progress" or "add a progress bar"
during multi-step work and drives the renderer using socket mode from a
pane at the bottom of the agent's tmux window. changes to flag
names, defaults, or output layout need a matching edit to the skill.

### claude code mod

the [Claude Code mod](claude-code-mod/README.md) provides one tool,
`mcp__progress-bar-3000__progress`. pass an array of event strings in
`events`. start with `@set-phases` or a JSON reset containing a plan. the
mod opens the pane, forwards updates and closes its own pane on completion,
on `@close` or at session end. `/progress-bar` shows the current pane.

set `binary` to select the executable, `format` for the first row,
`barSort` for worker ordering and `pinMain` to `top` or `bottom` to keep
the opening bar in place. leave `pinMain` empty to sort all bars together.
the mod waits for all bars to finish by default. set `completeOn` to `main` to let the opening bar control automatic closure. Codex and other agents can use
the [bundled skill](skills/progress-bar-3000/SKILL.md).

## development

the `Makefile` pins `GOCACHE` and `GOMODCACHE` to in-repo directories, so
prefer it over raw `go` commands for cache hits.

| target | what it does |
|---|---|
| `make build` | `go build -o ./progress-bar-3000 .` |
| `make test` | `go test ./...` (takes about a second) |
| `make vet` | `go vet ./...` |
| `make smoke` | build, then run `scripts/smoke.sh`, an interactive visual walkthrough of every mode (needs a tty) |
| `make clean` | remove the built binary |

package layout:

| package | responsibility |
|---|---|
| `internal/cli` | cobra flag wiring into `config.Config` |
| `internal/config` | the `Config` struct, enums, and `Validate()` |
| `internal/input` | stdin and socket sources, line parsing for all three protocols, phase file loading |
| `internal/progress` | pure `State` with `Apply(event)`, percent, phase mapping, rate, and eta |
| `internal/format` | the template parser shared by `--format` and `--detail-format` |
| `internal/render` | colour profile handling and bar cell rasterisation |
| `internal/app` | the bubble tea model, `Run`, and the tty guard |

render tests call `View()` directly and strip ansi escapes before asserting
on text; follow that pattern in `internal/app/model_test.go` for new
rendering assertions.

## known quirks

- **interactive output needs a TTY.** use `--stderr` when stdout is a pipeline, or request a `plain` or `json` report.
- **interactive stdin is not read for events.** when stdin is a terminal,
  bubble tea owns it for keystrokes and the event reader is disabled. typing
  `@tick` at the prompt does nothing. use `--socket-path` to feed events
  interactively.
- **`--detail` needs `=`.** because the flag has an optional value, write
  `--detail=phase`, not `--detail phase`. the latter reads as `--detail=all`
  followed by a positional argument, which is rejected with
  `unknown command "phase"`.
- **`@set-phases` resets progress.** it zeroes the value and clears label
  and meta. send it before any ticks, or resend the value afterwards.
- **duplicate phase output.** the default `--format` prints `%{phase}`, and so
  does `--detail=phase`. drop one of them.
- **short panes collapse details and workers.** pin important bars and use `status` for the full list.
- **stdin EOF ends the display.** closing the pipe shows the last reported
  value and exits. it does not advance incomplete work to 100%.
  use socket mode for fallible workflows where the final state matters.
