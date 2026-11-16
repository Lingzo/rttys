<template>
  <el-dialog v-model="cmdModal" :title="$t('Execute command')" width="680px">
    <el-form ref="cmdForm" :model="cmdData" :rules="cmdRuleValidate" label-width="100px" label-position="left">
      <el-form-item :label="$t('Username')" prop="username">
        <el-input v-model="cmdData.username" />
      </el-form-item>
      <el-form-item :label="$t('Command')" prop="cmd">
        <el-input v-model="cmdData.cmd" type="textarea" :rows="10" :placeholder="t('cmd.scriptPlaceholder')" />
      </el-form-item>
    </el-form>
    <div class="command-help">
      <span class="execution-warning">{{ t('cmd.executionWarning') }}</span>
      <details class="help-details">
        <summary>{{ t('cmd.executionHelp') }}</summary>
        <p>{{ t('cmd.shellHint') }}</p>
      </details>
    </div>
    <template #footer>
      <el-button @click="showHistory">{{ t('cmd.history') }}</el-button>
      <el-button @click="cmdModal = false">{{ $t('Cancel') }}</el-button>
      <el-button type="primary" :loading="submitting" @click="doCmd">{{ $t('OK') }}</el-button>
    </template>
  </el-dialog>
  <el-dialog v-model="historyModal" :title="t('cmd.history')" width="min(1100px, 95vw)">
    <details class="history-help help-details">
      <summary>
        {{ t('cmd.historyHelp') }}
        <span v-if="history.length"> · {{ t('cmd.storageUsage', { count: history.length, size: (persistence.bytes / 1024).toFixed(1) }) }}</span>
      </summary>
      <p>{{ t('cmd.historyHint') }}</p>
    </details>
    <el-alert v-if="persistence.failed" :title="t('cmd.unsaved')" type="warning" :closable="false" />
    <el-alert v-else-if="history.length >= 100 || persistence.bytes > 4 * 1024 * 1024" :title="t('cmd.largeHistory')" type="warning" :closable="false" />
    <el-space wrap style="margin-bottom: 16px">
      <el-select v-model="selectedId" style="width: 400px">
        <el-option v-for="run in history" :key="run.id" :value="run.id"
          :label="`${new Date(run.started).toLocaleString()} · ${run.script.slice(0, 60)}`" />
      </el-select>
      <el-button :disabled="!selectedRun || pendingCount > 0" @click="deleteRun">{{ t('cmd.deleteRecord') }}</el-button>
      <el-button :disabled="!history.length" @click="exportHistory">{{ t('cmd.exportHistory') }}</el-button>
      <el-button :disabled="!history.some(run => !run.responses.some(isUnfinished))" @click="clearCompleted">{{ t('cmd.clearCompleted') }}</el-button>
    </el-space>
    <template v-if="selectedRun">
      <pre class="script">{{ selectedRun.script }}</pre>
      <p>{{ t('cmd.progress', { done: selectedRun.responses.length - pendingCount, total: selectedRun.responses.length }) }}</p>
      <el-space wrap style="margin-bottom: 16px">
        <el-input v-model="keyword" clearable :placeholder="t('cmd.filterPlaceholder')" style="width: 320px" />
        <el-select v-model="statusFilter" style="width: 150px">
          <el-option :label="t('cmd.all')" value="all" />
          <el-option :label="t('cmd.success')" value="success" />
          <el-option :label="t('cmd.failed')" value="failed" />
          <el-option :label="t('cmd.pending')" value="pending" />
          <el-option :label="t('cmd.queued')" value="queued" />
        </el-select>
        <el-input v-model="lineFilter" clearable :placeholder="t('cmd.lineFilter')" style="width: 260px" />
      </el-space>
      <el-table :data="filteredResponses" row-key="key" :empty-text="$t('No Response')">
        <el-table-column type="expand" width="40">
          <template #default="{ row }">
            <p v-if="row.err || row.msg">{{ $t('Error Code') }}: {{ row.err ?? '—' }} · {{ $t('Error Message') }}: {{ row.msg || '—' }}</p>
            <template v-if="row.stdout">
              <p>{{ $t('Stdout') }}</p>
              <pre class="output">{{ filterLines(row.stdout) }}</pre>
            </template>
            <template v-if="row.stderr">
              <p>{{ $t('Stderr') }}</p>
              <pre class="output">{{ filterLines(row.stderr) }}</pre>
            </template>
            <p v-if="!row.err && !row.msg && !row.stdout && !row.stderr">{{ t('cmd.noOutput') }}</p>
          </template>
        </el-table-column>
        <el-table-column prop="id" :label="$t('Device ID')" min-width="180" />
        <el-table-column prop="group" :label="$t('Group')" min-width="100" />
        <el-table-column :label="t('cmd.status')" width="110">
          <template #default="{ row }">{{ t(`cmd.${row.state}`) }}</template>
        </el-table-column>
        <el-table-column :label="$t('Status Code')" width="100">
          <template #header><span :title="t('cmd.exitCodeHint')">{{ $t('Status Code') }}</span></template>
          <template #default="{ row }">{{ row.code ?? '—' }}</template>
        </el-table-column>
        <el-table-column :label="t('cmd.summary')" min-width="300">
          <template #default="{ row }">
            <div class="summary" :class="{ failed: row.state === 'failed' }">{{ outputSummary(row) }}</div>
          </template>
        </el-table-column>
      </el-table>
    </template>
    <el-empty v-else :description="t('cmd.noHistory')" />
  </el-dialog>
</template>

<script setup>
import { ref, reactive, computed, useTemplateRef } from 'vue'
import { useCommandHistory } from '../commandHistory'
import { commandQueue, commandPayloadSize } from '../commandSupport'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import axios from 'axios'

const { t } = useI18n()
const props = defineProps({ selection: Array })
const { history, persistence, flush } = useCommandHistory(t)
const submitting = ref(false)

const cmdForm = useTemplateRef('cmdForm')
const cmdModal = ref(false)
const historyModal = ref(false)
const selectedId = ref(history.value[0]?.id)
const keyword = ref('')
const lineFilter = ref('')
const statusFilter = ref('all')
const cmdData = reactive({ username: '', cmd: '' })
const cmdRuleValidate = {
  username: [{ required: true, whitespace: true, message: t('username is required') }],
  cmd: [{ required: true, whitespace: true, message: t('command is required') }]
}
const selectedRun = computed(() => history.value.find(run => run.id === selectedId.value))
const isUnfinished = (row) => row.state === 'pending' || row.state === 'queued'
const pendingCount = computed(() => selectedRun.value?.responses.filter(isUnfinished).length || 0)
const filteredResponses = computed(() => {
  const search = keyword.value.toLowerCase()
  return (selectedRun.value?.responses || []).filter(row =>
    (statusFilter.value === 'all' || row.state === statusFilter.value) &&
    [row.id, row.group, row.stdout, row.stderr, row.msg, row.code, row.err]
      .some(value => String(value ?? '').toLowerCase().includes(search))
  )
})
const filterLines = (value = '') => {
  const search = lineFilter.value.toLowerCase()
  return search ? value.split('\n').filter(line => line.toLowerCase().includes(search)).join('\n') : value
}
const outputSummary = (row) => {
  const output = row.stdout?.trim() || (row.state === 'failed' ? row.stderr?.trim() || row.msg : '')
  if (!output) return t(row.state === 'queued' ? 'cmd.queued' : row.state === 'pending' ? 'cmd.waiting' : 'cmd.noOutput')
  const filtered = filterLines(output)
  return filtered.split('\n').find(line => line.trim()) || t('cmd.noMatchingOutput')
}
const decodeOutput = (value = '') => new TextDecoder().decode(Uint8Array.from(window.atob(value), ch => ch.charCodeAt(0)))

const showHistory = () => {
  cmdModal.value = false
  historyModal.value = true
}
const showCmdForm = () => {
  if (!props.selection?.length) {
    ElMessage.error(t('Please select the devices you want to operate'))
    return
  }
  cmdModal.value = true
}
const deleteRun = () => {
  if (pendingCount.value) return
  history.value = history.value.filter(run => run.id !== selectedId.value)
  selectedId.value = history.value[0]?.id
  flush()
}

const exportHistory = () => {
  const url = URL.createObjectURL(new Blob([JSON.stringify(history.value, null, 2)], { type: 'application/json' }))
  const link = document.createElement('a')
  link.href = url
  link.download = `rttys-command-history-${Date.now()}.json`
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
const clearCompleted = async() => {
  const confirmed = await ElMessageBox.confirm(t('cmd.confirmClear'), t('cmd.clearCompleted'), { type: 'warning' }).then(() => true).catch(() => false)
  if (!confirmed) return
  history.value = history.value.filter(run => run.responses.some(isUnfinished))
  if (!history.value.some(run => run.id === selectedId.value)) selectedId.value = history.value[0]?.id
  flush()
}

const doCmd = async() => {
  if (submitting.value) return
  submitting.value = true
  try {
    await prepareCmd()
  } finally {
    submitting.value = false
  }
}
const prepareCmd = async() => {
  if (!await cmdForm.value.validate().catch(() => false)) return
  const selection = props.selection.map(item => ({ id: item.id, group: item.group, proto: item.proto }))
  if (!selection.length) return
  const script = cmdData.cmd
  const username = cmdData.username
  if (script.includes('\0') || username.includes('\0')) {
    ElMessage.error(t('cmd.invalidScript'))
    return
  }
  if (commandPayloadSize(username, script) > 65535) {
    ElMessage.error(t('cmd.scriptTooLarge'))
    return
  }
  const confirmed = await ElMessageBox.confirm(t('devices.confirmExecution', {
    count: selection.length, groups: new Set(selection.map(item => item.group || '')).size
  }), t('Execute command'), { type: 'warning' }).then(() => true).catch(() => false)
  if (!confirmed) return
  // Never overwrite an earlier batch, including one whose requests are still running.
  const run = reactive({
    id: `${Date.now()}-${Math.random().toString(36).slice(2)}`,
    started: Date.now(),
    script,
    username,
    responses: selection.map((item, index) => ({
      ...item, key: String(index), state: 'queued', stdout: '', stderr: '', msg: ''
    }))
  })
  history.value.unshift(run)
  selectedId.value = run.id
  keyword.value = ''
  lineFilter.value = ''
  statusFilter.value = 'all'
  showHistory()
  // Queue outside the HTTP timeout: a device's timeout starts only when dispatched.
  Promise.allSettled(run.responses.map(row => commandQueue.run(async() => {
    row.state = 'pending'
    try {
      if (row.proto <= 4) throw new Error(t('cmd.unsupported'))
      const { data } = await axios.post(`/cmd/${encodeURIComponent(row.id)}`, {
        username: run.username,
        cmd: 'sh',
        params: ['-c', run.script]
      }, { params: { group: row.group, wait: 30 }, timeout: 40000 })
      if (!data || typeof data !== 'object' || (!data.err && typeof data.code !== 'number')) {
        throw new Error(t('cmd.invalidResponse'))
      }
      Object.assign(row, {
        code: data.code,
        err: data.err,
        msg: data.msg || '',
        stdout: decodeOutput(data.stdout),
        stderr: decodeOutput(data.stderr),
        state: data.err || data.code !== 0 ? 'failed' : 'success'
      })
    } catch (error) {
      row.state = 'failed'
      row.msg = error.response?.data?.error || error.message
      if (error.response?.status === 401) commandQueue.clear(new Error(t('cmd.sessionExpired')))
    }
  }).catch(error => {
    row.state = 'failed'
    row.msg = error.message
  }))).then(flush)
}

defineExpose({ showCmdForm, showHistory, resetCmdData: () => cmdForm.value?.resetFields() })
</script>

<style scoped>
.command-help {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
  font-size: 13px;
}
.execution-warning {
  color: var(--el-color-warning);
}
.help-details {
  color: var(--rttys-text-secondary, #9a9cb8);
  font-size: 13px;
}
.help-details summary {
  cursor: pointer;
}
.help-details p {
  line-height: 1.6;
  margin: 8px 0;
}
.history-help {
  margin-bottom: 12px;
}
.summary {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  font-family: monospace;
}
.summary.failed {
  color: var(--el-color-danger);
}
.script, .output {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  max-height: 360px;
  overflow: auto;
  padding: 12px;
  background: var(--rttys-bg-primary, #1a1b2e);
  color: var(--rttys-text-primary, #e0e0e0);
}
:deep(.el-table__expanded-cell) {
  background: var(--rttys-bg-primary, #1a1b2e);
  color: var(--rttys-text-primary, #e0e0e0);
  padding: 12px;
}
</style>
