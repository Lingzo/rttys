import test from 'node:test'
import assert from 'node:assert/strict'
import { nextTick } from 'vue'
import { useCommandHistory } from '../src/commandHistory.js'

function environment(username, initial = []) {
  const key = `rttys-command-history:${username}`
  const data = new Map([['username', username], [key, JSON.stringify(initial)]])
  const storage = {
    getItem(name) {
      return data.get(name) ?? null
    },
    setItem(name, value) {
      data.set(name, value)
    }
  }
  const window = new EventTarget()
  window.sessionStorage = storage
  globalThis.window = window
  globalThis.document = { visibilityState: 'visible' }
  return { key, data, storage, window }
}

const translate = key => key

test('reload interrupts pending and queued tasks without retrying and preserves completed output', () => {
  const env = environment('reload-test', [{
    id: 'run', script: 'echo test', responses: [
      { state: 'pending' }, { state: 'queued' }, { state: 'success', stdout: '完整输出\n' }
    ]
  }])
  const store = useCommandHistory(translate)
  assert.deepEqual(store.history.value[0].responses.map(row => row.state), ['unknown', 'not_sent', 'success'])
  assert.equal(store.history.value[0].responses[1].msg, 'cmd.queueInterrupted')
  assert.equal(store.history.value[0].responses[2].stdout, '完整输出\n')
  assert.equal(store.persistence.saved, true)
  assert.equal(JSON.parse(env.data.get(env.key))[0].responses[0].state, 'unknown')
})

test('reload keeps submitted tasks available for synchronization without resubmitting', () => {
  const env = environment('async-reload-test', [{
    id: 'run', script: 'echo test', responses: [
      { jobId: 'unconfirmed', state: 'pending' },
      { jobId: 'accepted', accepted: true, state: 'pending' },
      { state: 'queued' }
    ]
  }])
  const store = useCommandHistory(translate)
  assert.deepEqual(store.history.value[0].responses.map(row => row.state), ['pending', 'pending', 'not_sent'])
  assert.equal(JSON.parse(env.data.get(env.key))[0].responses[1].jobId, 'accepted')
  store.dismiss(store.history.value)
  assert.deepEqual(JSON.parse(env.data.get(`${env.key}:dismissed`)), ['unconfirmed', 'accepted'])
})

test('quota failure keeps memory and previous snapshot; manual cleanup can restore persistence', async() => {
  const env = environment('quota-test')
  const store = useCommandHistory(translate)
  const save = env.storage.setItem
  env.storage.setItem = () => {
    throw new Error('QuotaExceededError')
  }
  store.history.value.push({ id: 'run', script: 'new', responses: [] })
  await nextTick()
  store.flush()
  assert.equal(store.persistence.saved, false)
  assert.equal(store.history.value.length, 1)
  assert.deepEqual(JSON.parse(env.data.get(env.key)), [])
  env.storage.setItem = save
  store.flush()
  assert.equal(store.persistence.saved, true)
  assert.equal(JSON.parse(env.data.get(env.key))[0].script, 'new')
})

test('pending saves stay quiet; only actual persistence failures need a warning', async() => {
  const env = environment('warning-test')
  const store = useCommandHistory(translate)
  assert.equal(store.persistence.failed, false)
  store.history.value.push({ id: 'run', script: 'test', responses: [] })
  await nextTick()
  assert.equal(store.persistence.saved, false)
  assert.equal(store.persistence.failed, false)
  const save = env.storage.setItem
  env.storage.setItem = () => { throw new Error('QuotaExceededError') }
  store.flush()
  assert.equal(store.persistence.failed, true)
  env.storage.setItem = save
  store.flush()
  assert.equal(store.persistence.saved, true)
  assert.equal(store.persistence.failed, false)
})

test('pagehide flushes the latest results before a debounced save', async() => {
  const env = environment('pagehide-test')
  const store = useCommandHistory(translate)
  store.history.value.push({ id: 'run', script: 'test', responses: [] })
  await nextTick()
  assert.equal(store.persistence.saved, false)
  env.window.dispatchEvent(new Event('pagehide'))
  assert.equal(store.persistence.saved, true)
  assert.equal(JSON.parse(env.data.get(env.key)).length, 1)
})
