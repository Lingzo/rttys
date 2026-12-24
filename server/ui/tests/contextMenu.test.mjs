import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'

const source = readFileSync(new URL('../src/components/ContextMenu.vue', import.meta.url), 'utf8')

function setup(element) {
  const state = { content: { value: element }, model: { value: { x: 10, y: 20 } }, axis: { x: 10, y: 20 } }
  const context = vm.createContext(state)
  state.nextTick = callback => callback()
  state.window = { innerWidth: 390, innerHeight: 480 }
  vm.runInContext(source.slice(source.indexOf('const close ='), source.indexOf('const onMenuClick =')), context)
  const run = code => vm.runInContext(code, context)
  return { state, run, close(event) { state.event = event; run('close(event)') } }
}

test('outside click is safe while the menu DOM is not mounted', () => {
  const h = setup(null)
  h.close({ target: {}, clientX: 30, clientY: 40 })
  assert.equal(h.state.model.value, null)
})

test('inside/outside clicks use DOM containment rather than stale coordinates', () => {
  const child = {}
  const h = setup({ contains: target => target === child, clientWidth: 100, clientHeight: 100 })
  h.close({ target: child, clientX: 0, clientY: 0 })
  assert.notEqual(h.state.model.value, null)
  h.close({ target: {}, clientX: 30, clientY: 40 })
  assert.equal(h.state.model.value, null)
})
