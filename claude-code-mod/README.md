# Claude Code mod

a Claude Code mod that drives the `progress-bar-3000` renderer in a dedicated
tmux pane split below Claude's own pane. for Claude Code it replaces the
skill: the model calls one tool instead of composing shell commands, and the
mod looks after the pane from start to finish. other agents, such as Codex,
keep using [the skill](../skills/progress-bar-3000/SKILL.md).

this mod requires the v0.11.0 or newer renderer for `status` and `close`. the bundled binary in the release archive is ready to use.

## how it works

- the tool is `mcp__progress-bar-3000__progress`. it takes `{events: string[]}`,
  using the renderer's own event lines (`@value 1`, `@phase-name test`, JSON
  objects, ...).
- if no bar is running, the batch must open with `@set-phases a,b,c`, or with
  a JSON `reset` that carries `phases`. the mod translates legacy JSON
  `set_phases` events to `reset`. it starts the renderer with
  `tmux-start --phases ... --width full --output json --clear-border-format`.
  the renderer checks `TMUX` and `TMUX_PANE` together, splits Claude's own
  pane and clears only the new pane's border text. the mod saves the handles.
- fractional updates such as `@value 1.25` count toward progress even when
  the display rounds to whole percentages.
- every other batch goes through `progress-bar-3000 send --socket-path ...`.
  that command exits zero only once the renderer has applied the whole batch.
  if the renderer rejects a batch, the model gets the renderer's error.
- add a worker after the opening plan using
  `@add-bar worker=load,play`. target updates with `@bar main @tick` or
  `@bar worker @value 1`. remove the worker with `@remove-bar worker`.
  `@bar worker @pause`, `@bar worker @resume`, `@bar worker @finish`,
  `@bar worker @fail` and `@bar worker @cancel` control that worker. use
  `{"type":"update","bar":"worker","value":2,"total":5,"phase":"play"}`
  to change several fields at once.
- before reusing a pane, the mod queries `status --socket-path ... --json`
  and checks that the renderer PID matches the saved pane PID. if automatic
  cleanup has removed the socket, the next task can open a fresh pane.
  a timeout or PID mismatch preserves the handles and stops the operation.
- `@close` must be the last event in a batch. the mod sends any preceding
  events, then runs `close --socket-path ...` for the verified renderer.
  the renderer owns pane and socket cleanup. the mod requests the same
  cleanup at session end. it refuses JSON `close` and shell hooks
  (`@on-complete` and JSON `on_complete`).
- `/progress-bar` shows the pane, `/progress-bar close` closes it, and
  `/progress-bar @value 1 ; @phase-name test` sends events.

## config

set `completeOn` to `main` to close the pane when the opening bar finishes,
even with unfinished workers. leave it empty to wait for all active bars.
after adding a worker, use `@complete-on worker` to make it responsible for
completion, `@complete-on main` to return control to the opening bar or
`@complete-on` alone to wait for all bars.

`barSort` sets the initial [bar order](../README.md#sorting-and-moving-bars)
with renderer v0.8.1 or newer. leave it empty for the
default declaration order. choose `name` for alphabetical order or
`newest-first` or `oldest-first` to sort by age.
resetting a bar restarts its age. send `@move-bar main 0` for manual
placement or `@sort-bars index` to restore declaration order at runtime.

with renderer v0.9.0 or newer, set `pinMain` to `top` or
`bottom` to keep the opening bar in place while workers sort. leave
it empty to sort all bars together. send `@pin-top NAME`, `@pin-bottom NAME`
or `@unpin NAME` to [change pins](../README.md#pinning-bars) while running.
pins do not affect completion.

`binary` is the path to the renderer. leave it empty to use the binary that
`make build` puts in the checkout above this directory. use a matching build
with `tmux-start`, `send`, `status` and `close`.

`format` sets the first row when a new pane opens. leave it empty for the
default `%p %{percent}`. set it to `%p %{percent:2:7} %{rate:1}` for a
seven-column percentage with two decimal places and a rate with one.
this option requires v0.7.0 or newer. see the
[renderer templates](../README.md#format-templates) for all fields.

with v0.10.0 or newer, [change live layouts](../README.md#changing-formats-at-runtime)
by sending `@format %{bar} %p %{percent:2}` or
`@bar worker @detail-format %{phase} | %{label}`. a bare `@detail-format`
removes template rows. `@bar worker @reset-format` restores the shared
layout. `@reset-format` restores the shared startup defaults and keeps
individual overrides.

## install

the mod is named `progress-bar-3000`, the same as the skill plugin at the repo
root. install one or the other.

```sh
make build
claude --plugin-dir ./claude-code-mod     # one session
ln -s "$PWD/claude-code-mod" ~/.claude/skills/progress-bar-3000   # every session
claude plugin test claude-code-mod        # the tests stand in for tmux and the binary
```
