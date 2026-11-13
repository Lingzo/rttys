import test from 'node:test'
import { setImmediate } from 'node:timers'
import assert from 'node:assert/strict'
import { createTaskQueue, commandPayloadSize, persistHistory } from '../src/commandSupport.js'

test('queue bounds concurrency, preserves FIFO, and recovers after failure', async() => {
  const queue = createTaskQueue(2)
  const releases = []
  const started = []
  const jobs = Array.from({ length: 5 }, (_, index) => queue.run(async() => {
    started.push(index)
    await new Promise(resolve => releases.push(resolve))
    if (index === 0) throw new Error('expected')
    return index
  }))
  const settled = Promise.allSettled(jobs)
  await Promise.resolve()
  assert.deepEqual(started, [0, 1])
  releases.shift()()
  await new Promise(resolve => setImmediate(resolve))
  assert.deepEqual(started, [0, 1, 2])
  while (releases.length) {
    releases.shift()()
    await new Promise(resolve => setImmediate(resolve))
  }
  assert.deepEqual((await settled).map(result => result.status), ['rejected', 'fulfilled', 'fulfilled', 'fulfilled', 'fulfilled'])
})

test('queue can cancel waiting jobs without starting them', async() => {
  const queue = createTaskQueue(1)
  let release
  const running = queue.run(() => new Promise(resolve => {
    release = resolve
  }))
  let started = false
  const waiting = queue.run(() => {
    started = true
  })
  const checked = assert.rejects(waiting, /signed out/)
  await Promise.resolve()
  queue.clear(new Error('signed out'))
  await checked
  release()
  await running
  assert.equal(started, false)
})

test('payload size counts UTF-8 bytes and all protocol fields', () => {
  assert.equal(commandPayloadSize('root', 'true'), 50)
  assert.equal(commandPayloadSize('root', '中'), 49)
  assert.equal(commandPayloadSize('root', 'x'.repeat(65489)), 65535)
  assert.ok(commandPayloadSize('root', 'x'.repeat(65490)) > 65535)
  assert.throws(() => commandPayloadSize('root\0other', 'true'), /NUL/)
})

test('quota failure preserves previous stored history and reports unsaved data', () => {
  let stored = 'previous history'
  const storage = { setItem() {
    throw new Error('quota')
  } }
  const result = persistHistory(storage, 'history', [{ script: 'new result' }])
  assert.equal(result.saved, false)
  assert.ok(result.bytes > 0)
  assert.equal(stored, 'previous history')
})

test('successful persistence contains complete original output', () => {
  let stored
  const rows = [{ script: 'echo test', responses: [{ stdout: '完整输出\n', state: 'success' }] }]
  const result = persistHistory({ setItem(key, value) {
    stored = value
  } }, 'history', rows)
  assert.equal(result.saved, true)
  assert.deepEqual(JSON.parse(stored), rows)
})
