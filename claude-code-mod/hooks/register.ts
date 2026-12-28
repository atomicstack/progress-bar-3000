// drives the go progress-bar-3000 renderer in a tmux pane of its own. the mod
// draws nothing inside claude code: the renderer animates in its pane, so the
// prompt's ui thread does no work per frame.
//
// tmux-start validates the server and owns cleanup. later calls verify the
// renderer on its private socket before sending a batch or requesting close.

import { atom, read, update } from 'claude-code'
import type { EngineInterface, Register } from 'claude-code'

import type { OwnedPane } from '../types'

const COMMAND = 'progress-bar'
const MAX_EVENTS = 256

const owned = atom({ plugin: 'progress-bar-3000', key: 'pane' } as const, null)

const TOOL_DESCRIPTION = `drives a live progress bar in a tmux pane below the conversation. the default layout has two rows, a full-width gradient bar with the percentage, and one row showing the whole phase plan with the current phase highlighted.

use it for multi-phase tasks expected to take longer than 5-10 seconds. send a batch of events per call; the renderer validates the batch whole before anything applies, so an error changes nothing.

events (one string each):
- "@set-phases a,b,c" must be the first event of the first call: it opens the pane with that plan. sending it later replaces the plan and resets progress.
- "@set-total N" sets the denominator (defaults to the phase count).
- for named bars, "@sort-bars index", "@sort-bars name", "@sort-bars newest-first" or "@sort-bars oldest-first" sets automatic ordering. "@move-bar NAME INDEX" switches to manual order (zero-based). use names to target workers after sorting.
- "@pin-top NAME" and "@pin-bottom NAME" keep bars outside the sorted rows. "@unpin NAME" returns one to the active order. unpin a bar before moving it.
- with v0.10.0 or newer, "@format TEMPLATE" replaces the first row and "@detail-format TEMPLATE" replaces detail rows. omit the detail template to clear them. prefix with "@bar NAME" to override one bar. "@bar NAME @reset-format" restores inheritance. "@reset-format" restores shared startup defaults.
- "@value N" sets absolute progress; "@tick [N]" / "@inc N" add completed work.
- "@phase-name NAME" / "@phase INDEX" selects a phase (zero-based index).
- "@set-subphases x,y" / "@subphase-name x" / "@subphase INDEX" manage the current phase's children.
- "@label TEXT", "@meta key=value", "@reset".
- "@add-bar worker=load,play" adds a worker. target "@bar worker @pause", "@bar worker @resume", "@bar worker @finish", "@bar worker @fail" or "@bar worker @cancel". "@complete-on main" makes the opening bar control cleanup. bare "@complete-on" restores all bars.
- JSON updates may combine fields, e.g. {"type":"update","bar":"worker","value":2,"total":5,"phase":"play"}.
- "@close" (last in its batch) closes the pane without completing (use when the task fails or is abandoned).
- json objects are accepted too, e.g. {"type":"value","value":2,"phase":"build","subphase":"link"}; a first call may open with {"type":"reset","total":4,"phases":["fetch",{"name":"build","subphases":["compile","link"]}]}.

rules: advance only on completed work and change phase at real transitions; never manufacture progress on a timer. 100% means the declared work really finished: the pane then closes by itself. if work stops short, send "@close" rather than faking completion.

typical start: ["@set-phases build,test,review", "@phase-name build"]. typical milestone: ["@value 1", "@phase-name test"].`

type Runtime = {
  binary: string
  format: string
  barSort: string
  pinMain: string
  completeOn: string
  // one batch at a time: two parallel calls must not both open a pane.
  busy: Promise<void> | null
}

type Batch = {
  // the plan to open a pane with, when the batch starts one.
  phases: string | null
  // what goes over the socket, in order.
  events: string[]
  close: boolean
}

// how a batch opens a pane: its first event's plan, if it has one.
function openingPlan(first: string): { phases: string; forward: boolean } | null {
  const match = /^@set-phases\s+(.+)$/.exec(first.trim())
  if (match !== null) {
    // tmux-start sends this plan itself.
    return { phases: match[1]!.trim(), forward: false }
  }
  if (!first.trim().startsWith('{')) {
    return null
  }
  let event: unknown
  try {
    event = JSON.parse(first)
  } catch {
    return null
  }
  const { type, phases } = (event ?? {}) as { type?: unknown; phases?: unknown }
  if (type !== 'reset' || !Array.isArray(phases) || phases.length === 0) {
    return null
  }
  const names = phases.map(phase => (typeof phase === 'string' ? phase : (phase as { name?: unknown } | null)?.name))
  if (names.some(name => typeof name !== 'string' || name === '' || name.includes(','))) {
    return null
  }
  // the json event still goes over the socket: it carries totals and children.
  return { phases: names.join(','), forward: true }
}

// Reserve hooks and closure for the mod. Inspect decoded JSON too, including
// escaped keys or values and events with an explicit target prefix.
function checkedEvent(line: string): string {
  const body = line.replace(/^@bar(?:-index)?\s+\S+\s+/, '')
  let event: Record<string, unknown> | undefined
  if (body.startsWith('{')) {
    try {
      event = JSON.parse(body) as Record<string, unknown>
    } catch {
      throw new Error('invalid JSON event')
    }
  }
  if (/^@on-complete\b/.test(body) || event?.type === 'on_complete') {
    throw new Error('completion hooks are unavailable in the mod')
  }
  if ((line !== '@close' && /^@close\b/.test(body)) || event?.type === 'close') {
    throw new Error('use @close as the last event to close the owned pane')
  }
  if (event?.type === 'set_phases') {
    // Older mod clients used this spelling. The renderer accepts reset.
    return line.slice(0, line.length - body.length) + JSON.stringify({ ...event, type: 'reset' })
  }
  return line
}

function parse(lines: readonly string[], open: boolean): Batch {
  if (lines.length === 0) {
    throw new Error('no events were given')
  }
  if (lines.length > MAX_EVENTS) {
    throw new Error(`at most ${MAX_EVENTS} events per batch`)
  }
  const events = lines.map(line => line.trim()).filter(line => line !== '').map(checkedEvent)
  const closeAt = events.indexOf('@close')
  if (closeAt !== -1 && closeAt !== events.length - 1) {
    throw new Error('@close must be the last event of its batch')
  }
  const close = closeAt !== -1
  const forwarded = close ? events.slice(0, -1) : events
  if (!open || close) {
    return { phases: null, events: forwarded, close }
  }
  const plan = forwarded.length > 0 ? openingPlan(forwarded[0]!) : null
  if (plan === null) {
    throw new Error('no bar is running: open one with "@set-phases a,b,c" as the first event')
  }
  return { phases: plan.phases, events: plan.forward ? forwarded : forwarded.slice(1), close: false }
}

async function lock(rt: Runtime): Promise<() => void> {
  while (rt.busy !== null) {
    await rt.busy
  }
  let release: () => void = () => {}
  rt.busy = new Promise<void>(resolve => {
    release = resolve
  })
  return () => {
    rt.busy = null
    release()
  }
}

// the checkout's own renderer: `make build` puts it in the repo root, the
// directory above this mod's. the mod's directory is resolved first, because
// an install symlinked from ~/.claude/skills reports the link's path.
async function checkoutBinary($: EngineInterface): Promise<string> {
  const linked = $.plugin.root.replace(/\/\.claude-plugin\/?$/, '').replace(/\/$/, '')
  const resolved = await $.process.run(['realpath', linked])
  const pluginDir = resolved.exitCode === 0 && resolved.stdout.trim() !== '' ? resolved.stdout.trim() : linked
  return `${pluginDir.slice(0, pluginDir.lastIndexOf('/'))}/progress-bar-3000`
}

async function binaryPath($: EngineInterface, rt: Runtime): Promise<string> {
  if (rt.binary === '') {
    return checkoutBinary($)
  }
  if (!rt.binary.startsWith('~/')) {
    return rt.binary
  }
  const home = await $.env.get('HOME')
  if (home === undefined || home === '') {
    throw new Error(`cannot expand ${rt.binary}: HOME is unset`)
  }
  return `${home}${rt.binary.slice(1)}`
}

function failure(what: string, result: { exitCode: number; stdout: string; stderr: string }): Error {
  const detail = (result.stderr.trim() || result.stdout.trim() || `exit code ${result.exitCode}`).split('\n').slice(-3).join('; ')
  return new Error(`${what} failed: ${detail}`)
}

// An absent socket means automatic cleanup already ran. A timeout, bad
// response or different process is ambiguous. Retain the handles on failure
// so another call cannot accidentally open a second pane.
function missingSocket(stderr: string): boolean {
  return /^renderer socket does not exist(?::|$)/.test(stderr.trim())
}

async function livePane($: EngineInterface, rt: Runtime): Promise<{ pane: OwnedPane; bin: string } | null> {
  const pane = await read($, owned)
  if (pane === null) {
    return null
  }
  const bin = await binaryPath($, rt)
  const result = await $.process.run([bin, 'status', '--socket-path', pane.socket, '--json'], { timeoutMs: 10_000 })
  if (result.exitCode !== 0) {
    if (!missingSocket(result.stderr)) {
      throw failure('status', result)
    }
    await update($, owned, () => null)
    return null
  }
  let status: { pid?: number }
  try {
    status = JSON.parse(result.stdout) as { pid?: number }
  } catch {
    throw new Error('invalid renderer status')
  }
  if (status?.pid !== pane.pid) {
    throw new Error('renderer PID does not match the owned pane')
  }
  return { pane, bin }
}

function parseHandles(stdout: string): OwnedPane {
  let handles: Partial<OwnedPane>
  try {
    handles = JSON.parse(stdout) as Partial<OwnedPane>
  } catch {
    throw new Error(`tmux-start printed no handles: ${stdout.trim().slice(0, 200)}`)
  }
  const { pane, socket, pid, window } = handles
  if (typeof pane !== 'string' || typeof socket !== 'string' || typeof pid !== 'number' || typeof window !== 'string') {
    throw new Error(`tmux-start printed incomplete handles: ${stdout.trim().slice(0, 200)}`)
  }
  return { pane, socket, pid, window }
}

// tmux-start splits the pane claude runs in, whichever window is in view.
async function requireTmux($: EngineInterface): Promise<void> {
  if ((await $.env.get('TMUX')) === undefined || (await $.env.get('TMUX_PANE')) === undefined) {
    throw new Error('claude is not running inside tmux, so there is no pane to split')
  }
}

async function openPane($: EngineInterface, bin: string, phases: string, rt: Runtime): Promise<OwnedPane> {
  const args = [bin, 'tmux-start', '--phases', phases, '--width', 'full', '--output', 'json', '--clear-border-format']
  if (rt.format !== '') {
    args.push('--format', rt.format)
  }
  if (rt.barSort !== '') {
    args.push('--bar-sort', rt.barSort)
  }
  if (rt.pinMain !== '') {
    if (rt.pinMain !== 'top' && rt.pinMain !== 'bottom') {
      throw new Error('pinMain must be top, bottom or empty')
    }
    args.push(`--pin-${rt.pinMain}`, 'main')
  }
  if (rt.completeOn !== '') {
    if (rt.completeOn !== 'main') {
      throw new Error('completeOn must be main or empty. select a worker with @complete-on after adding it')
    }
    args.push('--complete-on', rt.completeOn)
  }
  const started = await $.process.run(args, { timeoutMs: 15_000 })
  if (started.exitCode !== 0) {
    throw failure('tmux-start', started)
  }
  const pane = parseHandles(started.stdout)
  await update($, owned, () => pane)
  return pane
}

async function closePane($: EngineInterface, bin: string, pane: OwnedPane): Promise<void> {
  const result = await $.process.run([bin, 'close', '--socket-path', pane.socket], { timeoutMs: 10_000 })
  if (result.exitCode !== 0 && !missingSocket(result.stderr)) {
    throw failure('close', result)
  }
  await update($, owned, () => null)
}

async function send($: EngineInterface, bin: string, pane: OwnedPane, events: readonly string[]): Promise<void> {
  if (events.length === 0) {
    return
  }
  const sent = await $.process.run([bin, 'send', '--socket-path', pane.socket, '--', ...events], { timeoutMs: 10_000 })
  if (sent.exitCode !== 0) {
    throw failure('send', sent)
  }
}

async function apply($: EngineInterface, rt: Runtime, lines: readonly string[]): Promise<string> {
  const release = await lock(rt)
  try {
    const live = await livePane($, rt)
    let pane = live?.pane ?? null
    const batch = parse(lines, pane === null)
    if (batch.close && pane === null) {
      return 'no bar is running'
    }
    if (pane === null) {
      await requireTmux($)
    }
    const bin = live?.bin ?? await binaryPath($, rt)
    let opened = false
    if (pane === null) {
      pane = await openPane($, bin, batch.phases!, rt)
      opened = true
    }
    await send($, bin, pane, batch.events)
    if (batch.close) {
      await closePane($, bin, pane)
      return `closed pane ${pane.pane}`
    }
    // an opening @set-phases went through tmux-start rather than the socket.
    const count = lines.filter(line => line.trim() !== '').length
    return `${opened ? `opened pane ${pane.pane}; ` : ''}applied ${count} event${count === 1 ? '' : 's'}`
  } finally {
    release()
  }
}

async function describe($: EngineInterface, rt: Runtime): Promise<string> {
  const release = await lock(rt)
  try {
    const live = await livePane($, rt)
    return live === null ? 'no bar is running' : `bar running in pane ${live.pane.pane} (socket ${live.pane.socket})`
  } finally {
    release()
  }
}

export const register: Register = (on, options) => {
  const rt: Runtime = {
    binary: typeof options.binary === 'string' ? options.binary.trim() : '',
    format: typeof options.format === 'string' ? options.format : '',
    barSort: typeof options.barSort === 'string' ? options.barSort.trim() : '',
    pinMain: typeof options.pinMain === 'string' ? options.pinMain.trim() : '',
    completeOn: typeof options.completeOn === 'string' ? options.completeOn.trim() : '',
    busy: null,
  }

  on('session.start', async ($, e, next) => {
    const started = await next(e)
    await $.tool.register({
      name: 'progress',
      description: TOOL_DESCRIPTION,
      inputSchema: {
        type: 'object',
        properties: {
          events: {
            type: 'array',
            items: { type: 'string' },
            minItems: 1,
            maxItems: MAX_EVENTS,
            description: 'event lines applied in order as one batch',
          },
        },
        required: ['events'],
      },
    })
    await $.command.register({
      name: COMMAND,
      description: 'show or close the progress bar pane, or send it events',
      argumentHint: '[close | <event> ; <event> ...]',
    })
    return started
  })

  // a pane left behind would outlive the work it reported on.
  on('session.end', async ($, e, next) => {
    await apply($, rt, ['@close'])
    return next(e)
  })

  on('tool.call', { tool: 'mcp__progress-bar-3000__progress' }, async ($, e) => {
    const input = e as unknown as Record<string, unknown>
    const events = input.events
    if (!Array.isArray(events) || events.some(line => typeof line !== 'string')) {
      // a caller that never loaded the schema needs the shape, not just the rule.
      const keys = Object.keys(input).filter(key => key !== 'tool')
      return {
        deny: `events must be an array of strings: expected {"events": ["@set-phases a,b", "@phase-name a"]}; got keys: ${keys.join(', ') || 'none'}`,
      }
    }
    try {
      return { result: await apply($, rt, events as string[]) }
    } catch (error) {
      return { deny: (error as Error).message }
    }
  })

  on('command.run', { command: COMMAND }, async ($, e) => {
    const args = e.args.trim()
    try {
      if (args === '') {
        return { text: await describe($, rt) }
      }
      const lines = args === 'close' ? ['@close'] : args.split(';').map(part => part.trim())
      return { text: await apply($, rt, lines) }
    } catch (error) {
      return { text: (error as Error).message }
    }
  })
}
