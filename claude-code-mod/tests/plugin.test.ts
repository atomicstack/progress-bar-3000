import { expect, mock, test } from 'claude-code/testing'
import type { On } from 'claude-code'

const TOOL = 'mcp__progress-bar-3000__progress'
const BIN = '<renderer>'
const HANDLES = { pane: '%7', socket: '/tmp/pb-123/p.sock', pid: 4242, window: '@1' }

type Runs = { command: { run: (input: never) => Promise<{ text?: string }> } }
const runCommand = ($: Runs, args = '') => $.command.run({ command: 'progress-bar', args } as never)

type World = { calls: string[][]; alive: boolean; sendFails: string | null; statusFails: string | null; closeFails: string | null; pid: number; raw: string[][] }

// stands in for tmux and the renderer binary: records each command, and
// answers as a pane that lives until it is killed or the bar completes.
function fakeHost(on: On, env: Record<string, string> = { HOME: '/home/me', TMUX: '/tmp/tmux-501/default,1,0', TMUX_PANE: '%1' }): World {
  const world: World = { calls: [], alive: false, sendFails: null, statusFails: null, closeFails: null, pid: HANDLES.pid, raw: [] }
  mock.env(on, env)
  on('process.run', async (_$, e) => {
    const argv = [...e.argv]
    world.raw.push(argv)
    // whichever renderer path the mod resolved, recorded under one name.
    world.calls.push(argv[0]?.endsWith('/progress-bar-3000') === true ? [BIN, ...argv.slice(1)] : argv)
    const result = { exitCode: 0, stdout: '', stderr: '', isStdoutTruncated: false, isStderrTruncated: false }
    const ok = (stdout = '') => ({ value: { ...result, stdout } })
    const isBin = argv[0]?.endsWith('/progress-bar-3000') === true
    if (isBin && argv[1] === 'tmux-start') {
      world.alive = true
      return ok(JSON.stringify(HANDLES) + '\n')
    }
    if (isBin && argv[1] === 'send') {
      if (world.sendFails !== null) {
        return { value: { ...result, exitCode: 1, stderr: world.sendFails } }
      }
      if (argv.includes('@value 3')) {
        world.alive = false
      }
      return ok()
    }
    // a symlinked install: the mod's directory resolves into the checkout.
    if (argv[0] === 'realpath') {
      return ok('/checkout/claude-code-mod\n')
    }
    if (isBin && (argv[1] === 'status' || argv[1] === 'close')) {
      const error = world.alive ? (argv[1] === 'status' ? world.statusFails : world.closeFails) : 'renderer socket does not exist'
      if (error !== null) {
        return { value: { ...result, exitCode: 1, stderr: error } }
      }
      if (argv[1] === 'status') {
        return ok(JSON.stringify({ pid: world.pid, bars: [{ name: 'main', value: 1, total: 3, status: 'running' }] }))
      }
      world.alive = false
    }
    return ok()
  })
  return world
}

const named = (world: World, ...prefix: string[]) =>
  world.calls.filter(argv => prefix.every((part, i) => argv[i] === part))

test('without a binary option the mod runs the checkout binary beside its own directory', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  // resolved through any symlink, so ~/.claude/skills/<link> finds the checkout.
  expect(named(world, 'realpath').length).toBe(1)
  expect(world.raw.find(argv => argv[1] === 'tmux-start')?.[0]).toBe('/checkout/progress-bar-3000')
})

test('the first batch opens a pane with its plan, then sends the rest over the socket', async ($, on) => {
  const world = fakeHost(on)
  const result = await $.tool.call({ tool: TOOL, events: ['@set-phases build,test,review', '@phase-name build'] })
  expect(result.deny).toBeUndefined()
  expect(String(result.result)).toContain('opened pane %7')
  expect(named(world, BIN, 'tmux-start')).toEqual([[BIN, 'tmux-start', '--phases', 'build,test,review', '--width', 'full', '--output', 'json', '--clear-border-format']])
  expect(named(world, 'tmux')).toEqual([])
  expect(named(world, BIN, 'send')).toEqual([[BIN, 'send', '--socket-path', '/tmp/pb-123/p.sock', '--', '@phase-name build']])
})

test('the format option sets the first row when starting a pane', { options: { format: '%p %{percent:2:7}' } }, async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  expect(named(world, BIN, 'tmux-start')[0]?.slice(-2)).toEqual(['--format', '%p %{percent:2:7}'])
})

test('barSort configures startup and live ordering events stay in one batch', { options: { barSort: 'newest-first' } }, async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  expect(named(world, BIN, 'tmux-start')[0]?.slice(-2)).toEqual(['--bar-sort', 'newest-first'])
  const events = ['@add-bar worker=build,test', '@sort-bars oldest-first', '@move-bar worker 0']
  await $.tool.call({ tool: TOOL, events })
  expect(named(world, BIN, 'send')[0]?.slice(-3)).toEqual(events)
})

test('later batches reuse the pane', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b,c'] })
  const result = await $.tool.call({ tool: TOOL, events: ['@value 1', '@phase-name b'] })
  expect(String(result.result)).toBe('applied 2 events')
  expect(named(world, BIN, 'tmux-start').length).toBe(1)
  expect(named(world, BIN, 'send')).toEqual([[BIN, 'send', '--socket-path', '/tmp/pb-123/p.sock', '--', '@value 1', '@phase-name b']])
})

test('a json reset with a structured plan opens the pane and still goes over the socket', async ($, on) => {
  const world = fakeHost(on)
  const reset = '{"type":"reset","total":4,"phases":["fetch",{"name":"build","subphases":["compile","link"]}]}'
  const result = await $.tool.call({ tool: TOOL, events: [reset] })
  expect(result.deny).toBeUndefined()
  expect(named(world, BIN, 'tmux-start')[0]?.[3]).toBe('fetch,build')
  expect(named(world, BIN, 'send')[0]?.slice(-1)).toEqual([reset])
})

test('without a running bar, a batch must open with a plan', async ($, on) => {
  const world = fakeHost(on)
  const result = await $.tool.call({ tool: TOOL, events: ['@value 1'] })
  expect(String(result.deny)).toContain('@set-phases')
  expect(world.calls.filter(argv => argv[0] === BIN).length).toBe(0)
})

test('a call without an events array is told the expected shape and the keys it sent', async ($, on) => {
  const world = fakeHost(on)
  const deny = String((await $.tool.call({ tool: TOOL, message: '@set-phases a,b' } as never)).deny)
  expect(deny).toContain('{"events": [')
  expect(deny).toContain('got keys: message')
  expect(world.calls.filter(argv => argv[0] === BIN).length).toBe(0)
})

test('once the bar completes and its pane closes itself, the next batch opens a new one', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b,c'] })
  await $.tool.call({ tool: TOOL, events: ['@value 3'] })
  expect(String((await $.tool.call({ tool: TOOL, events: ['@value 1'] })).deny)).toContain('no bar is running')
  await $.tool.call({ tool: TOOL, events: ['@set-phases x,y'] })
  expect(named(world, BIN, 'tmux-start').length).toBe(2)
})

test('@close uses the verified renderer and leaves cleanup to it', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  const result = await $.tool.call({ tool: TOOL, events: ['@label failed', '@close'] })
  expect(String(result.result)).toBe('closed pane %7')
  expect(named(world, BIN, 'send').at(-1)?.slice(-1)).toEqual(['@label failed'])
  expect(named(world, BIN, 'status')).toEqual([[BIN, 'status', '--socket-path', HANDLES.socket, '--json']])
  expect(named(world, BIN, 'close')).toEqual([[BIN, 'close', '--socket-path', HANDLES.socket]])
  expect(named(world, 'tmux')).toEqual([])
  expect(named(world, 'rm')).toEqual([])
  expect(named(world, 'rmdir')).toEqual([])
  expect(await runCommand($)).toEqual({ text: 'no bar is running' })
})

test('@close must end its batch', async ($, on) => {
  fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  expect(String((await $.tool.call({ tool: TOOL, events: ['@close', '@value 1'] })).deny)).toContain('last event')
})

test('completion hooks are refused: the renderer already owns the pane cleanup', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  expect((await $.tool.call({ tool: TOOL, events: ['@on-complete rm -rf ~'] })).deny).toBeDefined()
  expect((await $.tool.call({ tool: TOOL, events: ['{"type":"on_complete","command":"true"}'] })).deny).toBeDefined()
  expect(named(world, BIN, 'send').length).toBe(0)
})

test('a rejected batch reports the renderer error', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  world.sendFails = 'event 1: unknown control command "bogus"'
  expect(String((await $.tool.call({ tool: TOOL, events: ['@bogus'] })).deny)).toContain('unknown control command')
})

test('outside tmux nothing starts', async ($, on) => {
  const world = fakeHost(on, { HOME: '/home/me' })
  expect(String((await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })).deny)).toContain('not running inside tmux')
  expect(world.calls.length).toBe(0)
})

test('the binary option takes an absolute path as given', { options: { binary: '/opt/pb/progress-bar-3000' } }, async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  expect(world.raw[0]?.[0]).toBe('/opt/pb/progress-bar-3000')
})

test('the command reports the pane and closes it', async ($, on) => {
  const world = fakeHost(on)
  await runCommand($, '@set-phases a,b ; @phase-name a')
  expect(await runCommand($)).toEqual({ text: 'bar running in pane %7 (socket /tmp/pb-123/p.sock)' })
  expect(await runCommand($, 'close')).toEqual({ text: 'closed pane %7' })
  expect(world.alive).toBe(false)
})

test('pinMain pins the opening bar and live pins pass through in order', { options: { pinMain: 'top' } }, async ($, on) => {
  const world = fakeHost(on)
  const events = ['@add-bar worker=build,test', '@pin-bottom worker', '@unpin main', '@pin-top worker']
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b', ...events] })
  expect(named(world, BIN, 'tmux-start')[0]?.slice(-2)).toEqual(['--pin-top', 'main'])
  expect(named(world, BIN, 'send')[0]?.slice(-events.length)).toEqual(events)
})

test('live format events keep their templates and targets in a single batch', async ($, on) => {
  const world = fakeHost(on)
  const events = [
    '@format %{bar} %p %{percent:2:7}',
    '@add-bar worker',
    '@bar worker @detail-format %{phase} | %{label}',
    '{"type":"detail_format","bar":"worker","templates":["%{phases}","%{rate:1}"]}',
    '@bar worker @reset-format',
  ]
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b', ...events] })
  expect(named(world, BIN, 'send')).toEqual([[BIN, 'send', '--socket-path', '/tmp/pb-123/p.sock', '--', ...events]])
})

test('completeOn selects main independently of pins and worker updates', { options: { completeOn: 'main' } }, async ($, on) => {
  const world = fakeHost(on)
  const events = [
    '@add-bar worker=load,play', '@complete-on worker', '@bar worker @pause', '@bar worker @resume',
    '{"type":"update","bar":"worker","value":1,"total":3,"if_generation":2}',
    '@bar worker @finish',
  ]
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b', ...events] })
  expect(named(world, BIN, 'tmux-start')[0]?.slice(-2)).toEqual(['--complete-on', 'main'])
  expect(named(world, BIN, 'send')[0]?.slice(-events.length)).toEqual(events)
})

test('temporary status and close failures preserve the owned pane', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  world.statusFails = 'timeout reading status'
  expect(String((await $.tool.call({ tool: TOOL, events: ['@set-phases x,y'] })).deny)).toContain('timeout')
  expect(String((await runCommand($)).text)).toContain('timeout')
  world.statusFails = null
  world.closeFails = 'renderer too busy'
  expect(String((await $.tool.call({ tool: TOOL, events: ['@close'] })).deny)).toContain('too busy')
  world.closeFails = null
  expect(String((await $.tool.call({ tool: TOOL, events: ['@tick'] })).result)).toContain('applied')
  expect(named(world, BIN, 'tmux-start').length).toBe(1)
  expect(named(world, BIN, 'send').length).toBe(1)
})

test('a different renderer at the saved path gets no close or events', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  world.pid++
  expect((await $.tool.call({ tool: TOOL, events: ['@close'] })).deny).toBeDefined()
  expect((await $.tool.call({ tool: TOOL, events: ['@tick'] })).deny).toBeDefined()
  expect(named(world, BIN, 'close').length).toBe(0)
  expect(named(world, BIN, 'send').length).toBe(0)
})

test('only a final @close can request closure and hooks cannot be encoded in JSON', async ($, on) => {
  const world = fakeHost(on)
  await $.tool.call({ tool: TOOL, events: ['@set-phases a,b'] })
  for (const event of ['{"type":"close"}', '@bar main @close', '{"type":"on\\u005fcomplete","command":"true"}']) {
    expect((await $.tool.call({ tool: TOOL, events: [event] })).deny).toBeDefined()
  }
  expect(named(world, BIN, 'send').length).toBe(0)
  expect(named(world, BIN, 'close').length).toBe(0)
})

test('legacy set_phases opens via the supported JSON reset event', async ($, on) => {
  const world = fakeHost(on)
  const event = '{"type":"set_phases","phases":["a",{"name":"b","subphases":["x"]}]}'
  const result = await $.tool.call({ tool: TOOL, events: [event] })
  expect(result.deny).toBeUndefined()
  expect(named(world, BIN, 'tmux-start')[0]?.[3]).toBe('a,b')
  expect(named(world, BIN, 'send')[0]?.at(-1)).toBe(event.replace('set_phases', 'reset'))
})
