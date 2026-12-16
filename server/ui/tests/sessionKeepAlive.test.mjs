import test from 'node:test'
import assert from 'node:assert/strict'
import { startSessionKeepAlive } from '../src/sessionKeepAlive.js'

const flush = () => new Promise(resolve => setImmediate(resolve))

function setup(request = async() => {}) {
  const windowTarget = new EventTarget()
  const documentTarget = new EventTarget()
  documentTarget.visibilityState = 'visible'
  let tick
  let cleared = false
  let calls = 0
  let expired = 0
  const stop = startSessionKeepAlive({
    request: options => { calls++; return request(options) },
    onExpired: () => expired++,
    windowTarget,
    documentTarget,
    setIntervalFn: (callback, delay) => {
      assert.equal(delay, 60000)
      tick = callback
      return 123
    },
    clearIntervalFn: id => { assert.equal(id, 123); cleared = true }
  })
  return { windowTarget, documentTarget, tick: () => tick(), stop,
    get calls() { return calls }, get expired() { return expired }, get cleared() { return cleared } }
}

test('keeps an open tab alive, including background tabs; checks focus, visibility and network recovery', async() => {
  const h = setup()
  await flush()
  assert.equal(h.calls, 1)
  h.documentTarget.visibilityState = 'hidden'
  h.tick()
  await flush()
  assert.equal(h.calls, 2)
  h.windowTarget.dispatchEvent(new Event('focus'))
  await flush()
  h.windowTarget.dispatchEvent(new Event('online'))
  await flush()
  h.documentTarget.visibilityState = 'visible'
  h.documentTarget.dispatchEvent(new Event('visibilitychange'))
  await flush()
  assert.equal(h.calls, 5)
  h.stop()
  h.tick()
  h.windowTarget.dispatchEvent(new Event('focus'))
  h.documentTarget.dispatchEvent(new Event('visibilitychange'))
  await flush()
  assert.equal(h.calls, 5)
  assert.equal(h.cleared, true)
})

test('does not overlap requests; stopping aborts and ignores late failures', async() => {
  let reject
  let signal
  const h = setup(options => { signal = options.signal; return new Promise((resolve, fail) => { reject = fail }) })
  await flush()
  h.tick()
  h.windowTarget.dispatchEvent(new Event('online'))
  assert.equal(h.calls, 1)
  h.stop()
  assert.equal(signal.aborted, true)
  reject({ response: { status: 401 } })
  await flush()
  assert.equal(h.expired, 0)
})

test('401 reports expiry once and stops; network failures allow retry', async() => {
  let error = new Error('offline')
  const h = setup(async() => { throw error })
  await flush()
  assert.equal(h.expired, 0)
  error = { response: { status: 401 } }
  h.tick()
  await flush()
  assert.equal(h.expired, 1)
  assert.equal(h.cleared, true)
  h.tick()
  assert.equal(h.calls, 2)
})
