import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'

const source = readFileSync(new URL('../src/components/RttyTerm.vue', import.meta.url), 'utf8')

// Execute the component's actual handlers with lightweight reactive/DOM stubs.
function setup() {
  const state = {
    isDragging: { value: false },
    isConnected: { value: true },
    socket: { readyState: 1 },
    WebSocket: { OPEN: 1 },
    transferState: { active: false },
    fileCtx: { modal: false, file: null },
    pendingDropFile: null,
    dragDepth: 0,
    downloadDialog: { visible: false },
    uploads: 0
  }
  state.triggerUpload = () => state.uploads++
  const context = vm.createContext(state)
  const start = source.indexOf('const resetDragging =')
  vm.runInContext(source.slice(source.indexOf('const canStartTransfer ='), source.indexOf('const triggerUpload =')), context)
  vm.runInContext(source.slice(start, source.indexOf('const cancelTransfer =')), context)
  const run = code => vm.runInContext(code, context)
  state.event = { dataTransfer: { types: ['Files'], files: [{ name: 'test.txt' }] } }
  return { state, run }
}

test('dragging into the upload dialog must not enable the terminal overlay', () => {
  const { state, run } = setup()
  state.fileCtx.modal = true
  run('onDragOver(event)')
  assert.equal(state.isDragging.value, false)
  run('onDropFile(event)')
  assert.equal(state.uploads, 0)
})

test('nested drag events do not flicker even when relatedTarget is null', () => {
  const { state, run } = setup()
  state.event.relatedTarget = null
  run('onDragEnter(event); onDragEnter(event); onDragLeave(event)')
  assert.equal(state.isDragging.value, true)
  run('onDragLeave(event)')
  assert.equal(state.isDragging.value, false)
  assert.equal(state.dragDepth, 0)
})

test('dropping a file clears the overlay and starts only one upload', () => {
  const { state, run } = setup()
  run('onDragOver(event); onDropFile(event)')
  assert.equal(state.isDragging.value, false)
  assert.equal(state.uploads, 1)
  assert.equal(state.pendingDropFile.name, 'test.txt')
})

test('dropping while the transport is closing cannot retain a pending file', () => {
  const { state, run } = setup()
  state.socket.readyState = 3
  run('onDragEnter(event); onDropFile(event)')
  assert.equal(state.uploads, 0)
  assert.equal(state.pendingDropFile, null)
  assert.equal(state.isDragging.value, false)
})

test('a disabled terminal clears stale drag state and cannot start uploads', () => {
  const { state, run } = setup()
  run('onDragOver(event)')
  state.transferState.active = true
  run('onDragOver(event)')
  assert.equal(state.isDragging.value, false)
  run('onDropFile(event)')
  assert.equal(state.uploads, 0)
})
