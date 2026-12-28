# claude code mod

a claude code mod that drives the `progress-bar-3000` renderer in a dedicated
tmux pane split below claude's own pane. for claude code it replaces the
skill: the model calls one tool instead of composing shell commands, and the
mod looks after the pane from start to finish. other agents, such as codex,
keep using [the skill](../skills/progress-bar-3000/SKILL.md).

claude code itself draws nothing, so the bar animates in its own pane and
costs the prompt's ui thread nothing.

## how it works

- the tool is `mcp__progress-bar-3000__progress`. it takes `{events: string[]}`,
  using the renderer's own event lines (`@value 1`, `@phase-name test`, json
  objects, ...).
- if no bar is running, the batch must open with `@set-phases a,b,c`, or with
  a json `reset` that carries `phases`. the mod then runs
  `progress-bar-3000 tmux-start --phases ... --width full --output json`
  against `$TMUX_PANE`. the pane splits from claude's own pane, whichever
  window is in view. the mod clears the new pane's `pane-border-format` and
  keeps the returned handles in mod state.
- fractional updates such as `@value 1.25` count toward progress even when
  the display rounds to whole percentages.
- every other batch goes through `progress-bar-3000 send --socket-path ...`.
  that command exits zero only once the renderer has applied the whole batch.
  if the renderer rejects a batch, the model gets the renderer's error.
- with v0.7.0 or newer, add a worker after the opening plan using
  `@add-bar worker=load,play`. target updates with `@bar main @tick` or
  `@bar worker @value 1`. remove the worker with `@remove-bar worker`.
  the mod uses the default completion rule, so all active bars must finish.
  for a designated completion bar, use [named bars](../README.md#named-bars)
  via `tmux-start --complete-on NAME` directly.
- at 100%, the hook that `tmux-start` registered removes the socket directory
  and kills the pane. the next batch sees that the pane's pid no longer
  matches, and forgets the pane.
- `@close`, which must be the last event in its batch, kills only the pane the
  mod owns, after checking its pid. it also removes the pane's socket
  directory. the mod does the same at session end.
- the mod refuses `@on-complete` and json `on_complete`, because they would
  replace the cleanup hook.
- `/progress-bar` shows the pane, `/progress-bar close` closes it, and
  `/progress-bar @value 1 ; @phase-name test` sends events.

## config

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
`make build` puts in the checkout above this directory. it needs v0.4.0 or
newer, for `tmux-start` and `send`.

`format` sets the first row when a new pane opens. leave it empty for the
default `%p %{percent}`. set it to `%p %{percent:2:7} %{rate:1}` for a
seven-column percentage with two decimal places and a rate with one.
this option requires v0.7.0 or newer. see the
[renderer templates](../README.md#format-templates) for all fields.

with a renderer built from this checkout, [change live layouts](../README.md#changing-formats-at-runtime)
by sending `@format %{bar} %p %{percent:2}` or
`@bar worker @detail-format %{phase} | %{label}`. a bare `@detail-format`
removes template rows. `@bar worker @reset-format` restores the shared
layout. `@reset-format` restores the shared startup defaults and keeps
individual overrides. v0.9.0 supports startup formats only.

## install

the mod is named `progress-bar-3000`, the same as the skill plugin at the repo
root. install one or the other.

```sh
make build
claude --plugin-dir ./claude-code-mod     # one session
ln -s "$PWD/claude-code-mod" ~/.claude/skills/progress-bar-3000   # every session
claude plugin test claude-code-mod        # the tests stand in for tmux and the binary
```
