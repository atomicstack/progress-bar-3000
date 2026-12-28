---
name: progress-bar-3000
description: use for multi-step or long-running agent tasks with known milestones, such as builds, deployments and batch jobs, when a live terminal progress bar is useful. start a tmux pane with one or more bars in one call, send acknowledged progress and phase/subphase events, and close the owned pane automatically on completion.
---

# progress-bar-3000

a terminal progress renderer. report completed work; it draws the bar. use socket mode for fallible agent workflows: stdin EOF ends the display at the last value even when the producer failed.

the separate `claude-code-mod/` progress tool replaces this workflow only in claude code. codex and other agents continue using this skill and the binary directly; they do not require the mod tool.

## one-call start, one-line updates

these helpers require v0.4.0 or newer. in a checkout, run `make build` once if needed and use the absolute path to its `progress-bar-3000` binary. for a source-based plugin install, use `$CLAUDE_PLUGIN_ROOT/progress-bar-3000` after `make -C "$CLAUDE_PLUGIN_ROOT" build`. release installations can use the v0.4.0 or newer binary on `PATH`; `--on-start`, `tmux-start --clear-border-format` and comma-separated animations need v0.5.0. substitute that binary path for `progress-bar-3000` in every example; no `--help` probing is needed. v0.6.3 and newer print their version with `--version`; an older binary rejects the flag.

inside tmux, start the whole initialized display with one invocation:

```sh
progress-bar-3000 tmux-start --phases build,test,review --total 3 --width full --auto-close
```

success prints one json object with the **actual** `pane`, `socket`, `pid`, and `window` handles. save those handles in your task state; use the returned socket path literally in subsequent calls. shell variables and functions do not persist between agent tool calls. for example, if the returned socket is `/tmp/pb-123456/p.sock`:

```sh
progress-bar-3000 send --socket-path /tmp/pb-123456/p.sock '@value 1' '@phase-name test'
```

substitute your actual returned path; the example path is illustrative. emit this update only after the build succeeds. after tests pass, send value `2` and phase `review`; after review and all declared work succeed, send value `3`. the final update is acknowledged before the renderer closes its own pane.

to retain handles across independent shell calls, redirect startup output to a unique task-owned json file in your existing scratch directory. that file may have a long path; the socket itself remains in a short private directory. later, one line can extract its socket:

```sh
progress-bar-3000 send --socket-path "$(jq -r '.socket' /your/task/progress.json)" '@value 1' '@phase-name test'
```

`tmux-start --output shell` instead prints safely quoted `PB_PANE`, `PB_SOCK`, `PB_PID`, and `PB_WINDOW` assignments for callers that explicitly want shell state. use `eval "$(progress-bar-3000 tmux-start --phases build,test,review --output shell)"` only within a shell call that needs those variables; retain the handles separately for later calls.

## agent defaults at a glance

`tmux-start` supplies the renderer settings below automatically. `send` is a separate subcommand; renderer flags do not belong on it.

| renderer flag | agent default | notes |
|---|---|---|
| `--socket-path` | generated `/tmp/pb-…/p.sock` | private directory `0700`, socket `0600` |
| `--total` | verified step count | bootstrap defaults to the phase count |
| `--width` | `full` | fits the complete row, reserving space for percent/text; `0` means a 90% bar |
| `--style` | `gradient-granular` | filled gradient with fractional cells |
| `--tint-animation` | `cycle` | smooth colour cycling |
| `--format` | `'%p %{percent}'` | bar and percent only |
| `--detail-format` | `'%{phases}'` | exactly one detail row; initialize with `@set-phases` first |
| `--on-complete` | unset | user hooks are independent of tmux cleanup |

| helper flag | default | purpose |
|---|---|---|
| `tmux-start --bar NAME[=a,b]` | single `main` | repeat for independent named bars |
| `tmux-start --bar-sort MODE` | `index` | `index` for declaration order, `name` for text order, `newest-first` or `oldest-first` for age |
| `tmux-start --pin-top NAME` / `--pin-bottom NAME` | none | keep named bars above or below the sorted rows (repeatable, v0.9.0+) |
| `tmux-start --complete-on NAME` | all bars | select the bar that triggers cleanup |
| `tmux-start --detail-format TEMPLATE` | `%{phases}` | repeat for additional rows, empty for compact mode |
| `send --bar NAME` / `send --bar-index N` | unset | select a bar for the entire batch |
| `tmux-start --phases a,b,c` | optional with `--bar`, `--phase-file` or a file declaring workers | comma-separated, nonempty names |
| `tmux-start --total N` | phase count | positive work total |
| `tmux-start --width full` | `full` | full, automatic `0`, or positive columns |
| `tmux-start --format TEMPLATE` | `%p %{percent}` | nonempty single-line first row, e.g. `%p %{percent:2:7}`. the default second row is `%{phases}`. |
| `tmux-start --auto-close` | `true` | remove its socket directory and pane on completion; `--auto-close=false` disables this |
| `tmux-start --clear-border-format` | `false` | empty only the new pane's `pane-border-format`; the border line remains |
| `tmux-start --output json` | `json` | json handles or `shell` assignments |
| `tmux-start --timeout 10s` | `10s` | bounded startup and initial-frame verification |
| `send --socket-path PATH` | required | use the actual returned socket |
| `send --json` | `false` | require json objects instead of mixed event lines |
| `send --timeout 3s` | `3s` | deadline for connection, delivery and acknowledgement |

## mandatory agent rules

1. advance only on completed work and change phase at transitions, including tests and review. during long phases, use meaningful fractional steps or visible subphases. never manufacture progress on a timer. explain genuine waits. 100% means the declared task or batch really finished.
2. use `tmux-start` when the plan is known. for a single bar it sends `@set-phases` before any other event, sets total/value, selects the first phase, enables automatic closure and verifies the initial frame. `@set-phases` resets progress; do not resend it at each milestone.
3. require `send` to exit zero. zero confirms the renderer applied every event in the batch. missing/refused sockets, rejected events, and missing/invalid acknowledgements exit nonzero. after a timeout or lost reply, events may already have applied: do not blindly retry `@tick` or other non-idempotent batches. query the saved socket with `status` before deciding how to recover.
4. a successful acknowledgement confirms state application, not a rendered pixel or successful cleanup command. bootstrap checks the initial frame; capture the exact saved pane when diagnosing display problems, rather than after every successful update. after final completion, verify the saved pane is absent. do not create extra panes to repair a stalled one.
5. by default use one bar plus one phase row, two rows high per bar. use full width in the parent pane's viewport and show phase information only once. when a plan genuinely cannot be known, manually start with `--detail=phase` instead of `--detail-format '%{phases}'`; this displays a name but does not create a plan.
6. clean up every pane you create. bootstrap does so on successful completion and rolls back failed startup. if task work fails below 100%, verify the recorded handles and use `close --socket-path` on that owned renderer; never fake completion to trigger cleanup. verify ownership using the saved handles, never kill processes by name.

## reusable workers and diagnostics

the following commands require v0.11.0 or newer for the renderer and sender. when using an older release, use its matching skill and binary. `tmux-start --config FILE` accepts the same JSON as the direct renderer. start with [the example](../../testdata/workers.json), editing the counts, dates and names to match the real job. file-level `defaults` apply to current and future workers. use `phase_mode: "manual"` when the number of items differs from the phase count. `step` follows whole values by default.

```sh
progress-bar-3000 check --config workers.json
progress-bar-3000 preview --config workers.json --columns 80
progress-bar-3000 tmux-start --config workers.json --width full --max-rows 8
```

`check` and `preview` can read events from stdin. neither runs hooks. for direct non-interactive use, `--output plain` and `--output json` report final state at EOF. `--stderr` redirects progress output. `--input-mode literal` counts all stdin lines including those beginning with `@` or `{`. `--strict` catches misplaced JSON fields and unknown tokens.

use `status` with the recorded socket. verify the returned renderer PID against the saved PID before manual closure. an ambiguous error is not proof of completion. a snapshot includes hidden bars, generation, pin, display index, owner, timers, totals, metadata and effective templates.

```sh
progress-bar-3000 status --socket-path "$sock" --json
progress-bar-3000 status --socket-path "$sock" --bar worker
```

capture the generation when assigning the job. for example, if it is `3` and eleven moves are complete, the following update changes the counters and selection in one request.

```sh
progress-bar-3000 send --socket-path "$sock" --request-id game57-move11 \
  '{"type":"update","bar":"worker","if_generation":3,"value":11,"total":85,"phase":"play","phase_mode":"manual","label":"move"}'
```

- a reset or re-creation changes the generation. stale updates reject the entire batch. use a new request ID per operation. retry identical lines and selectors with the original ID only within the same renderer’s last 1,024 identified batches. after eviction or restart reconcile absolute values.
- `update` and `add_bar` accept worker settings such as `value`, `total`, `unit`, `phases`, `phase`, `subphase`, `label`, `meta`, `format`, `detail_format` and `appearance`. `update` edits a plan without resetting. `@set-phases` still resets the job. delete one metadata key with `"meta":{"host":null}`. use `@set-total 0` to follow the current phase count.
- use `@pause` and `@resume` to stop and restart active time. `@fail` and `@cancel` preserve unsuccessful outcomes. `@finish` records actual success even when the total is unknown. `@complete-on NAME` switches the owner and a bare `@complete-on` restores all-bars completion.
- `--indeterminate` shows activity with no known total. `--reduced-motion` disables animation. `--hide-empty` drops empty details. `--stale-after 30s` expires old estimates. visible pins have priority when rows run out. `--linger 2s` allows time to read successful results.
- `@reset-format first` and `@reset-format details` clear one override. `@appearance {"ascii":true,"width":"full"}` replaces shared or targeted overrides. an empty object restores inheritance.
- useful fields include `%{remaining:1}`, `%{status}`, `%{unit}`, `%{idle}`, `%{eta:short}`, `%{timer:clock}`, `%{rate:bytes}`, `%12{label:right}` and `%{bar:run:value}`. `%{sum:value}` and `%{sum:total}` include workers of the same unit. `%{count:failed}` counts failed workers across the pane.

## named bars in one pane

use v0.7.0 or newer for multiple independent jobs. use the usual
single bar for one job. with named bars, declare each plan at startup instead
of passing `--phases`. the pane defaults to two rows per bar. the initial
`--format` and `--detail-format` templates repeat for every bar. for a compact
layout use `--format '%{bar} %p %{percent:2:7} %{phase}' --detail-format ''`.

```sh
progress-bar-3000 tmux-start --bar run=prepare,process,review --bar worker=load,play --complete-on run
```

save the returned handles as usual. use the actual socket path in place of
`"$sock"`. after completed work, these examples target the same worker.

```sh
progress-bar-3000 send --socket-path "$sock" --bar worker '@reset' '@set-total 85' '@label 2026-12-06 56/92 move'
progress-bar-3000 send --socket-path "$sock" --bar-index 1 '@value 10' '@phase-name play'
```

- names are unique. indices start at zero and shift on removal or sorting, so prefer
  names for concurrent producers. use `%{bar}` and `%{bar-index}` in templates.
- use `@add-bar NAME=phase1,phase2` and `@remove-bar NAME` to change the set.
  tmux resizes the same owned pane. a legacy bar keeps the name `main`.
- for mixed batches, prefix individual updates with `@bar NAME` or
  `@bar-index N`, or include JSON `bar` or `bar_index`. a missing or ambiguous
  target rejects the batch. a reset only affects the targeted bar.
- by default all active bars must finish. with `--complete-on run`, only
  run completion closes the pane. leave it below 100% until the entire job
  succeeds. the completion owner cannot be removed.

### ordering live bars

use v0.8.1 or newer for sorting and moving bars.
both the renderer and `tmux-start` accept `--bar-sort MODE`. the following events
operate on the whole pane, so omit the sender's `--bar` and `--bar-index`.

```sh
progress-bar-3000 send --socket-path "$sock" '@sort-bars name'
progress-bar-3000 send --socket-path "$sock" '@move-bar run 0'
progress-bar-3000 send --socket-path "$sock" '@sort-bars index'
```

`index` restores declaration and addition order. `name` sorts ascending
with case preserved. `newest-first` puts the most recently added or reset
bar first. `oldest-first` puts the oldest bar first. a manual move uses a zero-based destination and disables automatic
sorting until the next `@sort-bars`. explicit changes affect subsequent
events immediately. reset-driven movement happens at the end of the batch.
ordering leaves progress, phase plans and completion ownership intact.

### pinning a run above workers

use v0.9.0 or newer for pinning.

```sh
progress-bar-3000 tmux-start --bar run=prepare,process,review --bar worker-a --bar worker-b --pin-top run --bar-sort newest-first --complete-on run
```

keep the returned handles. `--pin-top run` controls placement and
`--complete-on run` controls cleanup. for a single opening plan with
`--phases`, use `--pin-top main` before adding workers. repeat either
`--pin-top` or `--pin-bottom` with distinct names in display order.

send `@pin-top NAME`, `@pin-bottom NAME` or `@unpin NAME` without a sender
selector. only unpinned bars sort or move, but indices include pinned bars.
use names across changes. removing a bar clears its pin.

## running inside tmux

`tmux-start` requires both `TMUX` and the agent's own `TMUX_PANE`. it parses the socket and server pid from `TMUX`, passes that exact socket with `tmux -S` for every operation (including rollback and completion), and refuses malformed context or a live server pid that differs from the inherited pid. it resolves that pane's window, then uses **the pane itself as the target**. tmux accepts a pane for `-t`: one split invocation both sizes the child and starts its shell command. it does not depend on whichever window the user is currently viewing.

the underlying form uses `tmux_socket` parsed from the verified `TMUX` value below:

```sh
tmux -S "$tmux_socket" split-window -d -v -l 2 -t "$TMUX_PANE" -P \
  -F '#{pane_id}\t#{pane_pid}\t#{window_id}' 'exec /absolute/path/to/progress-bar-3000 ...'
```

this illustrates the mechanism; use `tmux-start` for the complete runnable bootstrap. it shell-quotes the executable/arguments, verifies the returned window matches, and retains the exact pane id and pid. with `--clear-border-format` it also empties only the new pane's border format string using the correct argument order:

```sh
tmux -S "$tmux_socket" set-option -p -t "$PB_PANE" pane-border-format ""
```

missing tmux context, failed window lookup, startup errors or a missing initial frame fail nonzero. if a split reply is lost, rollback identifies the owned pane by its exact startup command and unique socket path in the original window. no `send-keys` step is needed. if a sandbox denies tmux or socket access, use a narrowly scoped escalation; do not infer success from empty output or retry unchanged commands repeatedly.

### stale tmux environment

an agent, persistent tool daemon, or saved shell snapshot can retain `TMUX` and `TMUX_PANE` after a pane closes or the tmux server restarts. the tool execution environment can differ from the user's live pane. tmux can return exit zero with an empty window id for a missing pane. older binaries report `tmux returned an invalid parent window id ""`; newer binaries identify the missing parent pane and suggest refreshing the environment. this is not evidence that the claude code mod replaced the codex skill.

inspect the inherited context and the live server without creating panes:

```sh
printf 'TMUX=%s\nTMUX_PANE=%s\n' "$TMUX" "$TMUX_PANE"
# remove the final session id and server pid; socket paths can contain commas.
tmux_context=${TMUX%,*}
tmux_socket=${tmux_context%,*}
tmux -S "$tmux_socket" display-message -p 'server_pid=#{pid} socket=#{socket_path}'
tmux -S "$tmux_socket" display-message -p -t "$TMUX_PANE" '#{pane_id}|#{window_id}'
```

treat `TMUX` and `TMUX_PANE` as one terminal identity. pane ids are only unique within a server: `%70` on one socket is unrelated to `%70` on another. never assume the default socket, scan servers and select a matching pane id, or substitute the current active pane. the existence of a pane, a matching working directory, and successful rendering do not establish that it belongs to this conversation.

if the server pid differs, the inherited pane is absent, or the user reports a different context, stop before any split or cleanup. obtain both values together from the actual calling terminal (or a verified live caller environment). a user-supplied pane id alone does not authorize retaining an unverified socket. do not rewrite shell snapshots or invent a new `TMUX` tuple to make a failed check pass. pass the verified pair explicitly to the command or relaunch the tool host with that context. changing a separate shell's variables will not update an already-running daemon or a saved snapshot. never guess a replacement pane, use the currently active pane as a fallback, or kill unrelated agent processes. if the intended pane cannot be established, report the unavailable progress display and continue the task without it.

## event recipes

`send` accepts one event per argument, or newline-delimited stdin when there are no event arguments. one invocation is a single batch: syntax is validated before any state changes; all events apply before the acknowledgement and before completion hooks start. use the same current binary for sender and renderer: older renderers do not support the acknowledgement envelope.

```sh
progress-bar-3000 send --socket-path "$sock" '@value 1' '@phase-name test'
printf '@value 2\n@phase-name review\n' | progress-bar-3000 send --socket-path "$sock"
progress-bar-3000 send --socket-path "$sock" --json '{"type":"value","value":2,"phase":"review"}'
```

these examples assume `sock` is set in the same shell call; otherwise substitute the saved socket path. limits are 256 events and 1 mib for the encoded request. success is silent. unknown parent/child selections retain the existing event semantics: they are ignored, not reported as delivery errors.

| event | effect |
|---|---|
| `@value N` | set absolute progress; fractional values supported |
| `@tick [N]` / `@inc N` | add completed work; tick defaults to one |
| `@set-total N` | change the denominator |
| `@phase-name NAME` / `@phase INDEX` | choose an existing parent; indices start at zero |
| `@set-phases a,b,c` | replace the plan and reset progress; set total/value again if needed |
| `@label TEXT` | set `%{label}` |
| `@meta key=value` | set `%{meta:key}` |
| `@reset` | reset progress, label/meta and rate samples; retain plans and re-arm the hook |
| `@on-complete COMMAND` | set a shell hook; omit command to clear it |

### subphases and combined updates

one level of children appears after the current parent, such as `build [compile] › test › review`. `%{phase}` includes the child suffix and `%{subphase}` is the bare child name.

```sh
progress-bar-3000 send --socket-path "$sock" '@phase-name build' '@set-subphases compile,link'
# change labels without changing progress:
progress-bar-3000 send --socket-path "$sock" '@subphase-name link'
# update progress and both labels together when that work completes:
progress-bar-3000 send --socket-path "$sock" --json '{"type":"value","value":1,"phase":"build","subphase":"link"}'
```

`phase` and `subphase` are optional on json `value` and `tick` events. an explicit parent overrides automatic value-to-phase selection for that event; without it the child targets the parent selected by the new value. json `phase` accepts `name` or `index` plus optional `subphase` to change both labels alone.

configure a future parent's children without selecting that parent:

```sh
progress-bar-3000 send --socket-path "$sock" --json '{"type":"set_subphases","phase":"test","subphases":["unit","integration"]}'
```

`@subphase INDEX` and `@subphase-name NAME` select the current parent's child. json `subphase` also accepts optional `phase` and either `name` or `index` (`name` wins). the first child is selected by default and each parent remembers its selection. replacing a child list selects its first entry; an empty list clears it. child changes do not advance progress, change totals, or re-arm hooks.

startup `--phase-file plan.json` accepts mixed names and objects:

```json
["fetch", {"name":"build","subphases":["compile","link"]}, "test"]
```

for a bootstrap-created pane, send a json `reset` with this `phases` array and the desired `total` while progress is still zero. `@reset` retains child plans and returns selections to their first entries. replacing the parent plan discards old children; structured json can provide replacements. reaching the last child never implies completion.

## optional animation effects

v0.5.0 and newer accept comma-separated renderer selections such as `--tint-animation interference,edge-glow,milestone-ripple`. any subset works; order does not matter, duplicates are ignored, and whitespace around names is trimmed. unknown names and empty list entries fail validation. omit the flag for no tint animations. the released single-value `pulse`, `shimmer` and `cycle` modes remain compatible and can also be combined.

interference continuously moves light through the fill; edge glow breathes at its boundary. milestone ripple runs only after a forward value/tick/increment update advances the filled fraction, fading within 1.4 seconds. phase/subphase changes, duplicate values and denominator-only changes do not trigger ripples. the newest ripple replaces the previous one; resets clear it. effects never change progress or delay completion hooks. there are no separate event-animation flags.

rendering order is fixed: cycle, interference, pulse, shimmer, edge glow, milestone ripple. `assets/demos/animation-reel.html` contains three individual truecolour granular demos and a combined reel. these are renderer flags; `send` and `tmux-start` retain their existing interfaces, and bootstrap still selects cycle. continuous animation indicates a live renderer, not proof that task work is advancing.

## completion and cleanup

automatic closure is independent of the user hook. after the successful final batch, the renderer acknowledges, exits and removes its socket. if work stops early or you disabled automatic closure, verify the saved server and renderer identities, then run `progress-bar-3000 close --socket-path "$sock"`. confirm the recorded pane is gone. with older versions that lack `close`, verify the saved pane PID and server against the original handles and remove only those owned resources. keep using `tmux -S "$tmux_socket"` for all manual tmux operations.

`--on-complete 'command'` configures a user hook at renderer startup. JSON uses `{"type":"on_complete","command":"..."}`. never install commands received from untrusted input.

hooks fire once when the actual value is at least a positive effective total, independent of rounding and animation. setting a hook after completion fires it immediately if none has fired. resets, including `@set-phases`, retain and re-arm the hook. replacing an already-fired hook does not re-arm it. a legacy single-bar batch containing completion, reset and completion can queue multiple invocations; hooks start in event order after acknowledgement.

`--on-start 'command'` runs once when the renderer starts, after its socket is listening, and always finishes before any completion hook. it is flag-only. in a tmux pane the renderer inherits that pane's `TMUX_PANE`, so a manual split can style its own pane, e.g. `--on-start 'tmux -S "${TMUX%,*,*}" set-option -p -t "$TMUX_PANE" pane-border-format ""'`. `tmux-start --clear-border-format` does the same for bootstrapped panes.

commands run serially through `/bin/sh -c`, inherit environment/cwd, receive no stdin, and write output to stderr. normal shutdown waits for hooks and reports failures nonzero; there is no hook timeout, so keep cleanup finite. labels and format tokens are not interpolated into commands. allow only trusted socket producers, because they can register shell commands.

## decimal places and alignment

use v0.7.0 or newer for custom numeric formats and `tmux-start --format`.

```sh
progress-bar-3000 tmux-start --phases build,test,review --format '%p %{percent:2:7}'
```

`%{percent:2}` shows `33.33%` at one third and `50.00%` at halfway.
`%{percent:2:7}` adds left padding to keep the bar length steady up to
`100.00%`. the first number sets decimal places (0–15), the optional
second number sets minimum columns (0–1024) including any suffix.
`%{value:2}` and `%{rate:1:8}` use the same syntax. the defaults are whole
percentages, whole values and two decimals for rates.

the renderer also accepts these tokens in
`--detail-format` when run directly. send the original fractional values
with `send`. formatting leaves progress and hook timing unchanged.

## changing live layouts

use v0.10.0 or newer for both the sender and renderer.

```sh
progress-bar-3000 send --socket-path "$sock" '@format %{bar} %p %{percent:2:7}'
progress-bar-3000 send --socket-path "$sock" --bar worker '@format %{bar} %p %{value}/%{total}' '@detail-format %{phase} | %{label}'
progress-bar-3000 send --socket-path "$sock" --json '{"type":"detail_format","bar":"worker","templates":["%{phases}","%{rate:1}"]}'
progress-bar-3000 send --socket-path "$sock" --bar worker '@reset-format'
```

without a selector, change the defaults for current and future bars. target
a name or display index to override the first row or the detail list
independently. a bare `@detail-format` hides template rows. use
`@reset-format` on a worker to inherit both defaults again or globally to
restore startup defaults while retaining overrides. use single-line
templates. tmux adjusts pane height after a batch. layout changes preserve
progress and completion hooks.

## socket mode without tmux

start the renderer in a tty using a short private directory:

```sh
sock_dir=$(mktemp -d /tmp/pb3.XXXXXX)
printf 'socket: %s/p.sock\n' "$sock_dir"
progress-bar-3000 --socket-path "$sock_dir/p.sock" --total 3 --width full \
  --style gradient-granular --tint-animation=cycle \
  --format '%p %{percent}' --detail-format '%{phases}'
# after the renderer exits normally:
rmdir "$sock_dir"
```

from another tool call, send `@set-phases build,test,review` first, then total/value and the first phase, using the printed socket path. the listener stays alive across client disconnects and completion; stop it explicitly or configure a suitable completion hook.

paths must be absolute and must not already exist. use a unique `0700` directory and `0600` socket. keep the socket in a short directory under `/tmp`, not a deep scratchpad or macos `$TMPDIR`: unix socket paths are byte-limited. usable limits are 103 bytes on macos and 107 on linux (104/108-byte `sun_path` storage including the terminator). overly long paths fail before binding with the actual byte count, platform limit, and a shorter-directory hint. `tmux-start` chooses a short unique path for you.

## appendix: legacy raw clients

prefer the built-in `send` command, including outside tmux. if working with an older renderer that lacks acknowledgements, a raw client can still send newline-delimited events. this compatibility fallback does **not** acknowledge application; a successful exit is insufficient. allow a bounded redraw delay and inspect the exact renderer pane after initialization and each incomplete milestone. after completion with a teardown hook, verify pane absence instead.

```sh
printf '@value 1\n@phase-name test\n' | /usr/bin/python3 -c '
import socket, sys
with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
    client.settimeout(2)
    client.connect(sys.argv[1])
    client.sendall(sys.stdin.buffer.read())
    client.shutdown(socket.SHUT_WR)
' /actual/short/socket/path
```

use the platform's python 3 executable if different. stdin carries events, so use `-c`, not a heredoc. short-lived netcat producers have sometimes exited successfully without delivering updates in agent environments; diagnose with observed renderer state, not assumptions about permissions or universal netcat behaviour.
