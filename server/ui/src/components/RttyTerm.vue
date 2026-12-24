<template>
  <div
    class="terminal-container"
    @dragenter.prevent="onDragEnter"
    @dragover.prevent="onDragOver"
    @dragleave="onDragLeave"
    @drop.prevent="onDropFile"
  >
    <div class="term-toolbar">
      <div class="toolbar-left">
        <span class="status-dot" :class="{ connected: isConnected }" />
        <span class="dev-title">{{ props.devid }}</span>
        <span v-if="groupName" class="group-badge">{{ groupName }}</span>
      </div>
      <div class="toolbar-right">
        <el-button size="small" text :disabled="!canStartTransfer()" @click="triggerUpload">
          <el-icon><UploadIcon /></el-icon>
          <span>{{ $t('Upload') }}</span>
        </el-button>
        <el-button size="small" text :disabled="!canStartTransfer()" @click="openDownloadDialog">
          <el-icon><DownloadIcon /></el-icon>
          <span>{{ $t('Download') }}</span>
        </el-button>
        <el-divider direction="vertical" />
        <el-button size="small" text :disabled="!isConnected" :title="$t('Find') + ' (Ctrl+F)'" @click="openFindBox">
          <el-icon><SearchIcon /></el-icon>
        </el-button>
        <el-button size="small" text :disabled="!isConnected" :title="$t('font-')" @click="updateFontSize(-1)">A-</el-button>
        <el-button size="small" text :disabled="!isConnected" :title="$t('font+')" @click="updateFontSize(1)">A+</el-button>
        <el-button size="small" text :disabled="!isConnected" :title="$t('Clear Scrollback')" @click="clearTerm">
          <el-icon><DeleteIcon /></el-icon>
        </el-button>
        <el-button size="small" text :disabled="!isConnected" :title="$t('split-right')" @click="emit('split', props.panelId, 'right')">◫</el-button>
        <el-button size="small" text :disabled="!isConnected" :title="$t('split-down')" @click="emit('split', props.panelId, 'down')">⬓</el-button>
        <el-button size="small" text :disabled="!isConnected" :title="$t('Virtual Keyboard')" @click="toggleKeyboard">⌨</el-button>
        <el-button v-if="!isConnected" size="small" type="primary" @click="reconnect">
          {{ $t('Reconnect') }}
        </el-button>
      </div>
    </div>

    <div ref="terminal" class="rtty-terminal" @contextmenu.prevent="showContextmenu" />

    <div v-if="isDragging" class="drop-overlay">
      <div class="drop-hint">{{ $t('Drop file here to upload to device') }}</div>
    </div>

    <transition name="find-box">
      <div v-if="transferState.active" class="transfer-banner">
        <div class="transfer-header">
          <span class="transfer-title">
            {{ transferState.mode === 'upload' ? $t('Uploading') : $t('Downloading') }}: {{ transferState.name }}
          </span>
          <el-button size="small" text type="danger" @click="cancelTransfer">{{ $t('Cancel') }}</el-button>
        </div>
        <el-progress
          v-if="transferState.mode === 'upload'"
          :percentage="transferPercent"
          :stroke-width="6"
          :show-text="false"
        />
        <el-progress
          v-else
          :percentage="100"
          :indeterminate="true"
          :stroke-width="6"
          :show-text="false"
        />
        <div class="transfer-meta">
          <span v-if="transferState.mode === 'upload'">
            {{ formatBytes(transferState.transferred) }} / {{ formatBytes(transferState.total) }} ({{ transferPercent }}%)
          </span>
          <span v-else>
            {{ formatBytes(transferState.transferred) }}
          </span>
        </div>
      </div>
    </transition>

    <RttyKeyboard v-show="showKeyboard" class="floating-keyboard" @keypress="handleKeypress" @close="hideKeyboard" />

    <el-dialog v-model="fileCtx.modal" :title="$t('Upload file to device')" :width="440" :before-close="cancelUploadDialog" @closed="focusTerm">
      <el-upload
        drag
        action="#"
        :show-file-list="false"
        :before-upload="beforeUpload"
      >
        <el-icon class="el-icon--upload"><UploadFilledIcon /></el-icon>
        <div class="el-upload__text">{{ $t('Drop file here or click to select') }}</div>
      </el-upload>
      <div v-if="fileCtx.file !== null" class="selected-file">
        <span class="selected-file-name">{{ fileCtx.file.name }}</span>
        <span class="selected-file-size">{{ formatBytes(fileCtx.file.size) }}</span>
      </div>
      <template #footer>
        <el-button @click="cancelUploadDialog()">{{ $t('Cancel') }}</el-button>
        <el-button type="primary" :disabled="!fileCtx.file || !canStartTransfer()" @click="doUploadFile">{{ $t('Upload') }}</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="downloadDialog.visible" :title="$t('Download file from device')" :width="440" @closed="focusTerm">
      <el-form @submit.prevent="submitDownload">
        <el-form-item :label="$t('File path')">
          <el-input
            ref="downloadInput"
            v-model="downloadDialog.path"
            :placeholder="$t('Enter file path on device (e.g. /tmp/app.log)')"
            clearable
            @keyup.enter="submitDownload"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="downloadDialog.visible = false">{{ $t('Cancel') }}</el-button>
        <el-button type="primary" :disabled="!downloadDialog.path.trim() || !canStartTransfer()" @click="submitDownload">{{ $t('Download') }}</el-button>
      </template>
    </el-dialog>

    <transition name="find-box">
      <div v-if="showFindBox" class="find-box" @keydown="onFindBoxKeydown">
        <el-input ref="findInput" v-model="findText" class="find-input" size="small" :placeholder="$t('Find')" clearable @keydown.enter="doFind('next')" />
        <el-checkbox-group v-model="findFlags" class="find-flags">
          <el-checkbox value="caseSensitive" :label="$t('Match Case')" />
          <el-checkbox value="wholeWord" :label="$t('Whole Word')" />
          <el-checkbox value="regex" :label="$t('Regular')" />
        </el-checkbox-group>
        <el-button size="small" @click="doFind('prev')">{{ $t('Prev') }}</el-button>
        <el-button size="small" @click="doFind('next')">{{ $t('Next') }}</el-button>
        <el-button size="small" text @click="showFindBox = false">✕</el-button>
      </div>
    </transition>

    <ContextMenu v-model="contextmenuPos" :menus="contextmenus" @click="onContextmenuClick" />
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted, onUnmounted, nextTick, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElLoading, ElMessage, ElMessageBox } from 'element-plus'
import {
  Upload as UploadIcon,
  Download as DownloadIcon,
  Search as SearchIcon,
  Delete as DeleteIcon,
  UploadFilled as UploadFilledIcon
} from '@element-plus/icons-vue'
import useClipboard from 'vue-clipboard3'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { SearchAddon } from '@xterm/addon-search'
import { WebLinksAddon } from '@xterm/addon-web-links'
import '@xterm/xterm/css/xterm.css'
import OverlayAddon from '../xterm-addon/xterm-addon-overlay'
import ContextMenu from '../components/ContextMenu.vue'
import RttyKeyboard from '../components/RttyKeyboard.vue'

const LoginErrorOffline = 4000
const LoginErrorBusy = 4001
const LoginErrorTimeout = 4002

const MsgTypeFileData = 0x03
const ReadFileBlkSize = 63 * 1024
const MaxUploadSize = 2 * 1024 * 1024 * 1024 // 2 GB, matches client limit
const AckBlkSize = 4 * 1024
const TextEnc = new TextEncoder()

const props = defineProps({
  devid: String,
  panelId: String
})

const emit = defineEmits(['split', 'close'])

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const { toClipboard } = useClipboard()

const groupName = computed(() => String(route.query.group ?? ''))

const terminal = useTemplateRef('terminal')
const contextmenuPos = ref(null)

const contextmenus = computed(() => [
  { name: 'copy', caption: t('Copy'), shortcut: 'Ctrl + Insert' },
  { name: 'paste', caption: t('Paste'), shortcut: 'Shift + Insert' },
  { name: 'clear', caption: t('Clear Scrollback'), separator: true },
  { name: 'find', caption: t('Find'), shortcut: 'Ctrl + F' },
  { name: 'clear-highlighting', caption: t('Clear Highlighting') },
  { name: 'font+', caption: t('font+'), shortcut: 'Ctrl + ↑' },
  { name: 'font-', caption: t('font-'), shortcut: 'Ctrl + ↓' },
  { name: 'upload', caption: t('Upload file'), shortcut: 'rtty -R', separator: true, disabled: !canStartTransfer() },
  { name: 'download', caption: t('Download file'), shortcut: 'rtty -S', disabled: !canStartTransfer() },
  { name: 'split-left', caption: t('split-left'), separator: true },
  { name: 'split-right', caption: t('split-right') },
  { name: 'split-up', caption: t('split-up') },
  { name: 'split-down', caption: t('split-down') },
  { name: 'close', caption: t('Close'), separator: true, danger: true }
])

const showFindBox = ref(false)
const findInput = useTemplateRef('findInput')
const findText = ref('')
const findFlags = ref([])

const downloadInput = useTemplateRef('downloadInput')
const downloadDialog = reactive({
  visible: false,
  path: ''
})

const isDragging = ref(false)
let dragDepth = 0
let pendingDropFile = null

const transferState = reactive({
  active: false,
  mode: 'upload',
  name: '',
  total: 0,
  transferred: 0
})

const transferPercent = computed(() => {
  if (!transferState.total) return 100
  return Math.min(100, Math.round((transferState.transferred / transferState.total) * 100))
})

const formatBytes = (bytes) => {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let val = bytes
  let idx = 0
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024
    idx++
  }
  return `${val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(1)} ${units[idx]}`
}

const focusTerm = () => {
  if (term) nextTick(() => term.focus())
}

const clearTerm = () => {
  if (term) {
    term.clear()
    term.focus()
  }
}

const openFindBox = () => {
  showFindBox.value = true
  nextTick(() => findInput.value?.focus())
}

const onFindBoxKeydown = (e) => {
  if (e.key === 'Escape') {
    showFindBox.value = false
  }
}

watch(() => showFindBox.value, (val) => {
  if (!val) {
    focusTerm()
  }
})

const fileCtx = reactive({
  modal: false,
  file: null,
  offset: 0,
  fr: null,
  name: '',
  chunks: []
})

let disposables = []
let socket = null
let term = null
let fitAddon = null
let searchAddon = null
let unack = 0
const showKeyboard = ref(false)
const isConnected = ref(false)

watch(() => [fileCtx.modal, downloadDialog.visible, showFindBox.value, transferState.active, isConnected.value],
  ([upload, download, find, transferring, connected]) => {
    if (upload || download || find || transferring || !connected) {
      contextmenuPos.value = null
      resetDragging()
    }
  })

const resetTransferState = () => {
  const fr = fileCtx.fr
  fileCtx.fr = null
  if (fr) {
    // Intentional cleanup must not run asynchronous failure handlers.
    fr.onload = null
    fr.onerror = null
    fr.onabort = null
    if (fr.readyState === FileReader.LOADING) fr.abort()
  }
  transferState.active = false
  transferState.name = ''
  transferState.total = 0
  transferState.transferred = 0
  fileCtx.modal = false
  fileCtx.file = null
  fileCtx.chunks = []
  fileCtx.offset = 0
  fileCtx.name = ''
  pendingDropFile = null
  downloadDialog.visible = false
  downloadDialog.path = ''
  resetDragging()
}

const notifyFileCanceled = (transport = socket) => {
  if (transport?.readyState === WebSocket.OPEN) {
    transport.send(JSON.stringify({ type: 'fileCanceled' }))
  }
}

const copyText = async(text) => {
  await toClipboard(text)
}

const showContextmenu = (e) => {
  if (fileCtx.modal || downloadDialog.visible || showFindBox.value) return
  contextmenuPos.value = { x: e.clientX, y: e.clientY }
}

const toggleKeyboard = () => {
  showKeyboard.value = !showKeyboard.value
}

const hideKeyboard = () => {
  showKeyboard.value = false
}

const handleKeypress = (keyData) => sendTermData(keyData)

const shellQuote = (s) => `'${s.replace(/'/g, '\'\\\'\'')}'`

const canStartTransfer = () => isConnected.value && socket?.readyState === WebSocket.OPEN && !transferState.active

const triggerUpload = () => {
  if (!canStartTransfer() || fileCtx.modal || downloadDialog.visible) return
  sendTermData('rtty -R\r')
  focusTerm()
}

const openDownloadDialog = () => {
  if (!canStartTransfer() || fileCtx.modal) return
  downloadDialog.path = ''
  downloadDialog.visible = true
  nextTick(() => downloadInput.value?.focus())
}

const submitDownload = () => {
  if (!canStartTransfer() || !downloadDialog.visible) return
  const path = downloadDialog.path.trim()
  if (!path) return
  downloadDialog.visible = false
  sendTermData(`rtty -S ${shellQuote(path)}\r`)
  focusTerm()
}

const resetDragging = () => {
  dragDepth = 0
  isDragging.value = false
}

const canDropFile = (e) => canStartTransfer() &&
  !fileCtx.modal && !downloadDialog.visible && !!e.dataTransfer?.types?.includes('Files')

const onDragEnter = (e) => {
  if (!canDropFile(e)) {
    resetDragging()
    return
  }
  dragDepth++
  isDragging.value = true
}

const onDragOver = (e) => {
  // The upload dialog owns its drag events; its drop handler stops bubbling.
  if (!canDropFile(e)) resetDragging()
  else isDragging.value = true
}

const onDragLeave = () => {
  // Browsers may report relatedTarget=null between nested xterm elements.
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) isDragging.value = false
}

const onDropFile = (e) => {
  resetDragging()
  if (!canDropFile(e)) return
  const file = e.dataTransfer?.files?.[0]
  if (!file) return
  pendingDropFile = file
  triggerUpload()
}

const cancelTransfer = () => {
  notifyFileCanceled()
  resetTransferState()
  ElMessage.info(t('File transfer cancelled'))
  focusTerm()
}

const onContextmenuClick = (name) => {
  if (name === 'copy') {
    const text = term?.getSelection()
    if (text) {
      copyText(text).catch(() => ElMessage.error(t('Copy failed')))
    }
  } else if (name === 'paste') {
    pasteFromClipboard()
  } else if (name === 'clear') {
    clearTerm()
  } else if (name === 'find') {
    openFindBox()
    return
  } else if (name === 'clear-highlighting') {
    searchAddon?.clearDecorations()
    term?.clearSelection()
  } else if (name === 'font+') {
    updateFontSize(1)
  } else if (name === 'font-') {
    updateFontSize(-1)
  } else if (name === 'upload') {
    triggerUpload()
    return
  } else if (name === 'download') {
    openDownloadDialog()
    return
  } else if (name === 'split-left') {
    emit('split', props.panelId, 'left')
  } else if (name === 'split-right') {
    emit('split', props.panelId, 'right')
  } else if (name === 'split-up') {
    emit('split', props.panelId, 'up')
  } else if (name === 'split-down') {
    emit('split', props.panelId, 'down')
  } else if (name === 'close') {
    emit('close', props.panelId)
  }

  focusTerm()
}

const pasteFromClipboard = async() => {
  try {
    if (!navigator.clipboard || !navigator.clipboard.readText) {
      ElMessage.info(t('Please use shortcut "Shift+Insert"'))
      return
    }

    const text = await navigator.clipboard.readText()
    if (text) {
      sendTermData(text)
    }
  } catch (error) {
    if (error.name === 'NotAllowedError') {
      ElMessageBox.alert(t('clipboard_instructions'), t('Clipboard Permission Required'), {
        type: 'warning'
      })
    } else {
      ElMessage.info(t('Please use shortcut "Shift+Insert"'))
    }
  }
}

const updateFontSize = (delta) => {
  if (!term) return
  const next = Math.min(32, Math.max(10, (term.options.fontSize || 15) + delta))
  term.options.fontSize = next
  fitAddon?.fit()
}

const doFind = (type) => {
  const options = {
    decorations: {
      matchBackground: '#2e7d32',
      matchBorder: '#2e7d32',
      matchOverviewRuler: '#2e7d32',
      activeMatchBackground: '#ff8f00',
      activeMatchBorder: '#ff8f00',
      activeMatchColorOverviewRuler: '#ff8f00'
    }
  }

  findFlags.value.forEach(v => {
    options[v] = true
  })

  if (type === 'next') {
    searchAddon?.findNext(findText.value, options)
  } else {
    searchAddon?.findPrevious(findText.value, options)
  }
}

const cancelUploadDialog = (done) => {
  // Only user cancellation notifies the device. Programmatic dialog closure
  // during disconnect, completion or cleanup must not cancel another transfer.
  if (fileCtx.modal) {
    notifyFileCanceled()
    resetTransferState()
  }
  if (typeof done === 'function') done()
}

const beforeUpload = (file) => {
  resetDragging()
  if (!canStartTransfer() || !fileCtx.modal) return false
  fileCtx.file = file
  return false
}

const sendFileInfo = (file) => {
  const msg = { type: 'fileInfo', size: file.size, name: file.name }
  socket.send(JSON.stringify(msg))
}

const readFileBlob = (fr, file, offset, size) => {
  try {
    const blob = file.slice(offset, offset + size)
    fr.readAsArrayBuffer(blob)
  } catch {
    fr.onerror?.()
  }
}

const doUploadFile = () => {
  if (!canStartTransfer() || !fileCtx.modal) return
  if (!fileCtx.file) {
    cancelUploadDialog()
    return
  }

  focusTerm()
  const file = fileCtx.file
  const uploadSocket = socket

  if (file.size > MaxUploadSize) {
    ElMessage.error(t('The file you will upload is too large(> 2 GB)'))
    return
  }

  fileCtx.modal = false

  transferState.active = true
  transferState.mode = 'upload'
  transferState.name = file.name
  transferState.total = file.size
  transferState.transferred = 0

  sendFileInfo(file)

  if (file.size === 0) {
    sendFileData(null)
    resetTransferState()
    ElMessage.success(t('File uploaded'))
    return
  }

  fileCtx.offset = 0

  const fr = new FileReader()
  fileCtx.fr = fr
  const isCurrentUpload = () => fileCtx.fr === fr && transferState.active &&
    transferState.mode === 'upload' && socket === uploadSocket
  const onReadFailure = () => {
    if (!isCurrentUpload()) return
    notifyFileCanceled(uploadSocket)
    resetTransferState()
    ElMessage.error(t('Failed to read file'))
    focusTerm()
  }
  fr.onerror = onReadFailure
  fr.onabort = onReadFailure
  fr.onload = e => {
    if (!isCurrentUpload() || !isConnected.value || uploadSocket.readyState !== WebSocket.OPEN) return
    fileCtx.offset += e.loaded
    transferState.transferred = fileCtx.offset
    sendFileData(new Uint8Array(fr.result))
    if (fileCtx.offset >= file.size) {
      ElMessage.success(t('File uploaded'))
      resetTransferState()
    }
  }
  readFileBlob(fr, file, fileCtx.offset, ReadFileBlkSize)
}

const sendTermData = (data) => {
  if (!socket || socket.readyState !== WebSocket.OPEN) return
  const encoded = TextEnc.encode(data)
  const buf = new Uint8Array(encoded.length + 1)
  buf[0] = 0
  buf.set(encoded, 1)
  socket.send(buf)
}

const sendFileData = (data) => {
  if (!socket || socket.readyState !== WebSocket.OPEN) return
  if (data !== null) {
    const buf = new Uint8Array(data.length + 2)
    buf[0] = 1
    buf[1] = MsgTypeFileData
    buf.set(data, 2)
    socket.send(buf)
  } else {
    socket.send(new Uint8Array([1, MsgTypeFileData]))
  }
}

const fitTerm = () => nextTick(() => fitAddon?.fit())

const dispose = () => {
  disposables.forEach(d => d.dispose())
  disposables = []
}

const closed = () => {
  if (term) {
    term.write('\n\n\r\x1B[1;3;31mConnection is closed.\x1B[0m')
  }
  dispose()
  isConnected.value = false
  resetTransferState()
  showKeyboard.value = false
}

const openTerm = () => {
  if (term) {
    term.dispose()
    term = null
  }
  if (terminal.value) {
    terminal.value.innerHTML = ''
  }

  term = new Terminal({
    allowProposedApi: true,
    cursorBlink: true,
    cursorStyle: 'bar',
    cursorInactiveStyle: 'none',
    fontSize: 15,
    fontFamily: '"JetBrains Mono", "Fira Code", Menlo, Monaco, Consolas, "Courier New", monospace',
    theme: {
      background: '#0f111a',
      foreground: '#e2e8f0',
      cursor: '#60a5fa',
      selectionBackground: 'rgba(96, 165, 250, 0.3)',
      black: '#1e293b',
      red: '#f87171',
      green: '#4ade80',
      yellow: '#facc15',
      blue: '#60a5fa',
      magenta: '#c084fc',
      cyan: '#22d3ee',
      white: '#e2e8f0',
      brightBlack: '#64748b',
      brightRed: '#fca5a5',
      brightGreen: '#86efac',
      brightYellow: '#fde047',
      brightBlue: '#93c5fd',
      brightMagenta: '#d8b4fe',
      brightCyan: '#67e8f9',
      brightWhite: '#f8fafc'
    }
  })

  term.loadAddon(new WebLinksAddon())

  fitAddon = new FitAddon()
  term.loadAddon(fitAddon)

  searchAddon = new SearchAddon()
  term.loadAddon(searchAddon)

  const overlayAddon = new OverlayAddon()
  term.loadAddon(overlayAddon)

  term.open(terminal.value)
  term.focus()

  disposables.push(term.onData(data => sendTermData(data)))
  disposables.push(term.onBinary(data => sendTermData(data)))

  disposables.push(term.onResize(size => {
    if (socket && socket.readyState === WebSocket.OPEN) {
      const msg = { type: 'winsize', cols: size.cols, rows: size.rows }
      socket.send(JSON.stringify(msg))
    }
    overlayAddon.show(term.cols + 'x' + term.rows)
  }))

  disposables.push(term.onKey(({ domEvent }) => {
    const e = domEvent
    if (e.ctrlKey || e.metaKey) {
      const key = e.key.toLowerCase()
      if (key === 'f') {
        e.preventDefault()
        openFindBox()
      } else if (key === 'arrowup') {
        updateFontSize(1)
      } else if (key === 'arrowdown') {
        updateFontSize(-1)
      }
    }
  }))

  window.addEventListener('rtty-resize', fitTerm)
  fitTerm()
  focusTerm()

  isConnected.value = true
}

const connectSocket = () => {
  const loading = ElLoading.service({
    lock: true,
    text: t('Requesting device to create terminal...'),
    background: 'rgba(15, 17, 26, 0.85)',
    customClass: 'rtty-loading'
  })

  const group = groupName.value
  const protocol = location.protocol === 'https:' ? 'wss://' : 'ws://'
  const wsUrl = `${protocol}${location.host}/connect/${encodeURIComponent(props.devid)}?group=${encodeURIComponent(group)}`

  socket = new WebSocket(wsUrl)
  socket.binaryType = 'arraybuffer'

  socket.addEventListener('close', (ev) => {
    loading.close()

    if (ev.code === LoginErrorOffline) {
      router.push('/error/offline')
    } else if (ev.code === LoginErrorBusy) {
      router.push('/error/full')
    } else if (ev.code === LoginErrorTimeout) {
      router.push('/error/timeout')
    } else {
      closed()
    }
  })

  socket.addEventListener('error', () => {
    loading.close()

    let href = `/connect/${encodeURIComponent(props.devid)}`
    if (group) {
      href += `?group=${encodeURIComponent(group)}`
    }
    window.location.href = href
  })

  socket.addEventListener('message', ev => {
    const data = ev.data

    if (typeof data === 'string') {
      const msg = JSON.parse(data)
      if (msg.type === 'login') {
        loading.close()
        openTerm()
      } else if (msg.type === 'sendfile') {
        fileCtx.name = msg.name
        fileCtx.chunks = []
        transferState.active = true
        transferState.mode = 'download'
        transferState.name = msg.name
        transferState.total = 0
        transferState.transferred = 0
        socket.send(JSON.stringify({ type: 'fileAck' }))
      } else if (msg.type === 'recvfile') {
        fileCtx.file = pendingDropFile
        pendingDropFile = null
        fileCtx.modal = true
        term?.blur()
      } else if (msg.type === 'fileAck') {
        if (transferState.active && transferState.mode === 'upload' && fileCtx.file && fileCtx.fr &&
          fileCtx.fr.readyState !== FileReader.LOADING && fileCtx.offset < fileCtx.file.size) {
          readFileBlob(fileCtx.fr, fileCtx.file, fileCtx.offset, ReadFileBlkSize)
        }
      } else if (msg.type === 'fileAbort') {
        if (transferState.active || fileCtx.modal || pendingDropFile) {
          resetTransferState()
          ElMessage.warning(t('File transfer aborted'))
          focusTerm()
        }
      }
    } else {
      const bytes = new Uint8Array(ev.data)

      if (bytes[0] === 0) {
        unack += bytes.length - 1
        term?.write(bytes.slice(1))

        if (unack > AckBlkSize) {
          const msg = { type: 'ack', ack: unack }
          socket.send(JSON.stringify(msg))
          unack = 0
        }
      } else {
        if (!transferState.active || transferState.mode !== 'download') {
          return
        }
        if (bytes.length === 1) {
          const blob = new Blob(fileCtx.chunks)
          const url = URL.createObjectURL(blob)
          const a = document.createElement('a')
          a.href = url
          a.download = fileCtx.name
          document.body.appendChild(a)
          a.click()

          setTimeout(() => {
            document.body.removeChild(a)
            window.URL.revokeObjectURL(url)
          }, 100)
          ElMessage.success(t('File downloaded'))
          resetTransferState()
        } else {
          const chunk = bytes.slice(1)
          fileCtx.chunks.push(chunk)
          transferState.transferred += chunk.length
          socket.send(JSON.stringify({ type: 'fileAck' }))
        }
      }
    }
  })
}

const reconnect = () => {
  if (socket) {
    socket.close()
    socket = null
  }
  connectSocket()
}

onMounted(() => {
  // Capture drop even when a nested uploader stops propagation, or it occurs
  // outside this terminal. Also clear cancelled drags and window switches.
  window.addEventListener('drop', resetDragging, true)
  window.addEventListener('dragend', resetDragging, true)
  window.addEventListener('blur', resetDragging)
  connectSocket()
})

onUnmounted(() => {
  window.removeEventListener('drop', resetDragging, true)
  window.removeEventListener('dragend', resetDragging, true)
  window.removeEventListener('blur', resetDragging)
  window.removeEventListener('rtty-resize', fitTerm)
  isConnected.value = false
  resetTransferState()
  dispose()
  if (term) term.dispose()
  if (socket) socket.close()
})
</script>

<style scoped>
  .terminal-container {
    height: 100%;
    display: flex;
    flex-direction: column;
    position: relative;
    overflow: hidden;
    background-color: #0f111a;
  }

  .term-toolbar {
    height: 36px;
    flex-shrink: 0;
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 0 10px;
    background: #171a26;
    border-bottom: 1px solid #262b3d;
    color: #cbd5e1;
    font-size: 13px;
    gap: 8px;
  }

  .toolbar-left {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }

  .status-dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: #ef4444;
    flex-shrink: 0;
  }

  .status-dot.connected {
    background: #22c55e;
  }

  .dev-title {
    font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
    font-weight: 600;
    color: #f1f5f9;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .group-badge {
    font-size: 11px;
    padding: 1px 6px;
    border-radius: 4px;
    background: rgba(96, 165, 250, 0.16);
    color: #93c5fd;
    white-space: nowrap;
  }

  .toolbar-right {
    display: flex;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
  }

  .toolbar-right :deep(.el-button.is-text) {
    color: #cbd5e1;
    padding: 4px 7px;
  }

  .toolbar-right :deep(.el-button.is-text:hover:not(.is-disabled)) {
    background: rgba(255, 255, 255, 0.08);
    color: #ffffff;
  }

  .rtty-terminal {
    flex: 1;
    min-height: 0;
    background-color: #0f111a;
  }

  :deep(.terminal) {
    padding: 6px 8px;
  }

  :deep(.xterm .xterm-viewport) {
    overflow-y: auto;
  }

  .drop-overlay {
    position: absolute;
    inset: 36px 0 0 0;
    z-index: 1002;
    background: rgba(15, 17, 26, 0.8);
    border: 2px dashed #60a5fa;
    display: flex;
    align-items: center;
    justify-content: center;
    pointer-events: none;
  }

  .drop-hint {
    color: #e2e8f0;
    font-size: 16px;
    font-weight: 500;
  }

  .transfer-banner {
    position: absolute;
    right: 16px;
    bottom: 16px;
    z-index: 1001;
    width: 300px;
    padding: 10px 12px;
    border-radius: 8px;
    background: rgba(23, 26, 38, 0.96);
    border: 1px solid #334155;
    box-shadow: 0 8px 24px rgba(0, 0, 0, 0.45);
    color: #e2e8f0;
  }

  .transfer-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 6px;
    gap: 8px;
  }

  .transfer-title {
    font-size: 12px;
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .transfer-meta {
    margin-top: 6px;
    font-size: 11px;
    color: #94a3b8;
    font-variant-numeric: tabular-nums;
  }

  .selected-file {
    margin-top: 12px;
    padding: 8px 10px;
    border-radius: 6px;
    background: rgba(96, 165, 250, 0.1);
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 8px;
    font-size: 13px;
  }

  .selected-file-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .selected-file-size {
    flex-shrink: 0;
    color: #94a3b8;
    font-size: 12px;
  }

  .floating-keyboard {
    position: absolute;
    bottom: 24px;
    left: 50%;
    transform: translateX(-50%);
    z-index: 999;
    box-shadow: 0 8px 32px rgba(0, 0, 0, 0.45);
    border-radius: 12px;
    background: rgba(248, 249, 250, 0.95);
    backdrop-filter: blur(10px);
    border: 1px solid rgba(255, 255, 255, 0.2);
    cursor: move;
    width: clamp(400px, 85vw, 700px);
  }

  .find-box {
    width: auto;
    position: absolute;
    top: 42px;
    right: 14px;
    z-index: 1001;
    background: rgba(23, 26, 38, 0.96);
    border: 1px solid #334155;
    border-radius: 8px;
    box-shadow: 0 6px 20px rgba(0, 0, 0, 0.45);
    padding: 6px 8px;
    display: flex;
    align-items: center;
    gap: 6px;
    color: #e2e8f0;
  }

  .find-box-enter-active,
  .find-box-leave-active {
    transition: all 0.2s cubic-bezier(.55, 0, .1, 1);
  }

  .find-box-enter-from,
  .find-box-leave-to {
    opacity: 0;
    transform: translateY(-16px);
  }

  .find-box-enter-to,
  .find-box-leave-from {
    opacity: 1;
    transform: translateY(0);
  }

  .find-input {
    width: 190px;
  }

  .find-flags {
    display: flex;
    gap: 6px;
  }

  :deep(.find-flags .el-checkbox) {
    margin-right: 2px;
    color: #cbd5e1;
  }
</style>
