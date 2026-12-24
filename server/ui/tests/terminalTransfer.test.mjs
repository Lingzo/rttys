import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import vm from 'node:vm'

const source = readFileSync(new URL('../src/components/RttyTerm.vue', import.meta.url), 'utf8')

// Exercise the actual component handlers. Only browser/network boundaries are faked.
function setup() {
  const readers = []
  class Reader {
    static LOADING = 1
    constructor() { this.readyState = 0; this.reads = 0; this.aborts = 0; readers.push(this) }
    readAsArrayBuffer(blob) {
      this.reads++
      if (Reader.throwOnRead) throw new Error('NotReadableError')
      this.readyState = 1
      this.blob = blob
    }
    abort() { this.readyState = 2; this.aborts++; this.onabort?.() }
    fail() { this.readyState = 2; this.onerror?.({ target: this }) }
    load(size) {
      this.result = new ArrayBuffer(size)
      this.readyState = 2
      this.onload?.({ loaded: size, target: this })
    }
  }
  const commands = []
  const messages = []
  const chunks = []
  const notices = []
  const state = {
    isConnected: { value: true }, transferState: { active: false, mode: 'upload' },
    isDragging: { value: false }, dragDepth: 0, pendingDropFile: null,
    fileCtx: { modal: false, file: null, offset: 0, chunks: [], fr: null },
    downloadDialog: { visible: false, path: '' }, downloadInput: { value: null },
    socket: { readyState: 1, send: data => messages.push(data) },
    WebSocket: { OPEN: 1, CLOSED: 3 }, FileReader: Reader,
    MaxUploadSize: 2048, ReadFileBlkSize: 64,
    nextTick: callback => callback(), focusTerm() {},
    sendTermData: data => commands.push(data), sendFileData: data => chunks.push(data),
    ElMessage: Object.fromEntries(['error', 'warning', 'success', 'info'].map(type => [type, text => notices.push({ type, text })])),
    t: text => text, term: null, dispose() {}, showKeyboard: { value: false }
  }
  const context = vm.createContext(state)
  function section(start, end) {
    assert.ok(source.includes(start), `missing handler section: ${start}`)
    vm.runInContext(source.slice(source.indexOf(start), source.indexOf(end)), context)
  }
  section('const resetTransferState =', 'const copyText =')
  section('const shellQuote =', 'const resetDragging =')
  section('const resetDragging =', 'const onContextmenuClick =')
  section('const cancelUploadDialog =', 'const sendTermData =')
  section('const closed =', 'const openTerm =')
  const run = code => vm.runInContext(code, context)
  const file = { name: 'test.bin', size: 100, slice(start, end) { return { size: Math.min(end, this.size) - start } } }
  return { state, run, readers, commands, messages, chunks, notices, file }
}

for (const reason of ['disconnected', 'socket closed', 'busy']) {
  test(`transfer entry points reject requests when ${reason}`, () => {
    const h = setup()
    if (reason === 'disconnected') h.state.isConnected.value = false
    if (reason === 'socket closed') h.state.socket.readyState = 3
    if (reason === 'busy') h.state.transferState.active = true
    h.run('triggerUpload(); openDownloadDialog()')
    assert.equal(h.commands.length, 0)
    assert.equal(h.state.downloadDialog.visible, false)

    h.state.downloadDialog.visible = true
    h.state.downloadDialog.path = '/tmp/test.bin'
    h.run('submitDownload()')
    assert.equal(h.commands.length, 0)

    h.state.fileCtx.modal = true
    h.state.fileCtx.file = h.file
    h.run('doUploadFile()')
    assert.equal(h.messages.length, 0)
    assert.equal(h.readers.reduce((sum, reader) => sum + reader.reads, 0), 0)
  })
}

test('disconnect closes dialogs, clears pending files and aborts the local reader without sending', () => {
  const h = setup()
  h.state.pendingDropFile = h.file
  h.state.fileCtx.modal = true
  h.state.fileCtx.file = h.file
  h.state.downloadDialog.visible = true
  h.state.downloadDialog.path = '/tmp/old-file'
  h.state.isDragging.value = true
  h.state.dragDepth = 2
  const reader = new h.state.FileReader()
  h.state.fileCtx.fr = reader
  reader.readAsArrayBuffer({})
  h.run('closed()')
  assert.equal(h.state.fileCtx.modal, false)
  assert.equal(h.state.downloadDialog.visible, false)
  assert.equal(h.state.downloadDialog.path, '')
  assert.equal(h.state.pendingDropFile, null)
  assert.equal(h.state.fileCtx.file, null)
  assert.equal(h.state.fileCtx.fr, null)
  assert.equal(h.state.isDragging.value, false)
  assert.equal(h.state.dragDepth, 0)
  assert.equal(reader.aborts, 1)
  assert.equal(h.messages.length, 0)
})

test('a file-picker result arriving after disconnect is ignored', () => {
  const h = setup()
  h.state.fileCtx.modal = true
  h.run('closed()')
  h.state.selectedFile = h.file
  h.run('beforeUpload(selectedFile)')
  assert.equal(h.state.fileCtx.file, null)
  assert.equal(h.messages.length, 0)
})

test('only explicit upload-dialog cancellation notifies the device, and only once', () => {
  const h = setup()
  h.state.fileCtx.modal = true
  h.state.fileCtx.file = h.file
  h.state.pendingDropFile = h.file
  h.run('cancelUploadDialog(); cancelUploadDialog()')
  assert.deepEqual(h.messages.map(JSON.parse), [{ type: 'fileCanceled' }])
  assert.equal(h.state.fileCtx.modal, false)
  assert.equal(h.state.pendingDropFile, null)
})

for (const failure of ['asynchronous error', 'unexpected abort', 'synchronous error']) {
  test(`file reading ${failure} cancels the device transfer and clears the UI`, () => {
    const h = setup()
    h.state.fileCtx.modal = true
    h.state.fileCtx.file = h.file
    if (failure === 'synchronous error') h.state.FileReader.throwOnRead = true
    h.run('doUploadFile()')
    const reader = h.readers.at(-1)
    if (failure === 'asynchronous error') reader.fail()
    if (failure === 'unexpected abort') reader.abort()
    assert.equal(h.state.transferState.active, false)
    assert.equal(h.state.fileCtx.fr, null)
    assert.equal(h.state.fileCtx.file, null)
    assert.equal(h.state.fileCtx.modal, false)
    assert.deepEqual(h.messages.map(JSON.parse).map(message => message.type), ['fileInfo', 'fileCanceled'])
    assert.equal(h.notices.filter(notice => notice.type === 'error').length, 1)
    assert.equal(h.chunks.length, 0)
  })
}

test('intentional cancellation detaches reader callbacks and ignores late events after a new upload', () => {
  const h = setup()
  h.state.fileCtx.modal = true
  h.state.fileCtx.file = h.file
  h.run('doUploadFile()')
  const previous = h.readers.at(-1)
  const lateLoad = previous.onload
  const lateError = previous.onerror
  previous.result = new ArrayBuffer(64)
  h.run('cancelTransfer()')
  assert.equal(previous.aborts, 1)
  assert.equal(h.notices.filter(notice => notice.type === 'error').length, 0)

  h.state.fileCtx.modal = true
  h.state.fileCtx.file = h.file
  h.run('doUploadFile()')
  const current = h.readers.at(-1)
  const messageCount = h.messages.length
  lateLoad({ loaded: 64 })
  lateError?.()
  assert.equal(h.state.fileCtx.fr, current)
  assert.equal(h.state.fileCtx.offset, 0)
  assert.equal(h.state.transferState.active, true)
  assert.equal(h.messages.length, messageCount)
  assert.equal(h.chunks.length, 0)
  assert.equal(h.notices.filter(notice => notice.type === 'error').length, 0)
})

test('successful and empty uploads finish without sending a cancellation', () => {
  for (const size of [0, 100]) {
    const h = setup()
    h.state.fileCtx.modal = true
    h.state.fileCtx.file = { ...h.file, size }
    h.run('doUploadFile(); doUploadFile()')
    if (size > 0) h.readers.at(-1).load(size)
    assert.equal(h.state.transferState.active, false)
    assert.equal(h.state.fileCtx.fr, null)
    assert.equal(h.notices.filter(notice => notice.type === 'success').length, 1)
    assert.equal(h.messages.filter(message => JSON.parse(message).type === 'fileCanceled').length, 0)
    assert.equal(h.chunks.length, 1)
  }
})

test('connected idle sessions can request upload and submit a download only once', () => {
  const h = setup()
  h.run('triggerUpload()')
  assert.deepEqual(h.commands, ['rtty -R\r'])
  h.run('openDownloadDialog()')
  h.state.downloadDialog.path = '/tmp/test.bin'
  h.run('submitDownload(); submitDownload()')
  assert.equal(h.commands.length, 2)
  assert.equal(h.state.downloadDialog.visible, false)
})
