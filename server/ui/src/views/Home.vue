<template>
  <el-container>
    <el-header class="header">
      <el-space>
        <el-button type="primary" round icon="Refresh" @click="handleRefresh" :disabled="loading">{{ $t('Refresh List') }}</el-button>
        <el-select v-model="group" filterable :placeholder="$t('ungrouped')" @change="changeGroup">
          <el-option :label="t('devices.allGroups')" :value="ALL_GROUPS" />
          <el-option v-for="item in groups" :key="item" :label="item == '' ? $t('ungrouped'): item " :value="item"/>
        </el-select>
        <el-input style="width:200px" v-model="filterString" search @input="handleSearch" :placeholder="$t('Please enter the filter key...')"/>
        <el-button @click="showCmdForm" type="primary">{{ $t('Execute command') }}</el-button>
        <el-button @click="rttyCmd.showHistory()">{{ $t('cmd.history') }}</el-button>
      </el-space>
      <el-space>
        <LanguageSelect />
        <span class="user-badge">
          <el-icon><UserIcon /></el-icon> {{ currentUser }}
          <el-tag v-if="currentRole === 'admin'" type="danger" size="small" style="margin-left: 4px">Admin</el-tag>
        </span>
        <el-divider direction="vertical" />
        <span class="device-count">{{ $t('device-count', {count: devlists.length}) }}</span>
        <el-divider direction="vertical" />
        <el-button v-if="currentRole === 'admin'" type="warning" @click="goAdmin">{{ $t('User Management') }}</el-button>
        <el-button type="primary" @click="handleLogout">{{ $t('Sign out') }}</el-button>
      </el-space>
    </el-header>
    <el-main>
      <el-tabs v-model="activeTab">
        <el-tab-pane :label="$t('Online Devices')" name="online">
          <el-card>
            <div v-if="selection.length" class="selection-bar">
              <span :title="t('devices.selectionHint')">{{ t('devices.selected', { count: selection.length, groups: selectedGroupCount }) }}</span>
              <el-button link type="primary" @click="selectAllMatching">{{ t('devices.selectMatching', { count: filteredDevices.length }) }}</el-button>
              <el-button link @click="clearSelection">{{ t('devices.clearSelection') }}</el-button>
            </div>
            <el-table ref="deviceTable" :row-key="deviceKey" height="calc(100vh - 320px)" v-loading="loading" :data="pagedevlists" :empty-text="$t('No devices connected')" @selection-change='handleSelection'>
              <el-table-column type="selection" reserve-selection width="44" />
              <el-table-column prop="id" :label="$t('Device ID')" width="190" show-overflow-tooltip>
                <template #default="{ row }">
                  <span class="dev-id-cell">
                    <el-tooltip :content="row.tls ? $t('TLS encrypted') : $t('Plaintext connection')" placement="top">
                      <el-icon :class="row.tls ? 'tls-on' : 'tls-off'" size="14">
                        <LockIcon v-if="row.tls" />
                        <UnlockIcon v-else />
                      </el-icon>
                    </el-tooltip>
                    <span class="dev-id-text">{{ row.id }}</span>
                  </span>
                </template>
              </el-table-column>
              <el-table-column prop="group" :label="$t('Group')" width="120" show-overflow-tooltip>
                <template #default="{ row }">{{ row.group || t('ungrouped') }}</template>
              </el-table-column>
              <el-table-column :label="$t('Connected time')" width="160">
                <template #default="{ row }">
                  <span class="time-cell">{{ formatTime(row.connected) }}</span>
                </template>
              </el-table-column>
              <el-table-column :label="$t('Uptime')" width="160">
                <template #default="{ row }">
                  <span class="time-cell">{{ formatTime(row.uptime) }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="ipaddr" :label="$t('ipaddr')" width="140" show-overflow-tooltip />
              <el-table-column prop="description" :label="$t('Description')" show-overflow-tooltip min-width="200" />
              <el-table-column :label="$t('Note')" min-width="160">
                <template #default="{ row }">
                  <div class="note-cell" :title="row.note || $t('Edit Note')" @click="editNote(row)">
                    <span v-if="row.note" class="note-text">{{ row.note }}</span>
                    <span v-else class="note-placeholder">—</span>
                    <el-icon class="note-edit-icon"><EditIcon /></el-icon>
                  </div>
                </template>
              </el-table-column>
              <el-table-column width="100" fixed="right">
                <template #default="{ row }">
                  <el-space size="large">
                <el-icon size="25" color="#e0e0e0" style="cursor:pointer;" @click="connectDevice(row)"><TerminalIcon /></el-icon>
                <el-icon size="25" color="#5b8def" style="cursor:pointer;" @click="connectDeviceWeb(row)"><IEIcon /></el-icon>
                  </el-space>
                </template>
              </el-table-column>
            </el-table>
            <template #footer>
              <el-pagination v-model:current-page="currentPage" v-model:page-size="pageSize" background layout="prev, pager, next, total,sizes" :total="filteredDevices.length" class="pagination"/>
            </template>
          </el-card>
        </el-tab-pane>

        <el-tab-pane :label="$t('Device History')" name="history">
          <el-card>
            <template #header>
              <el-space>
                <el-input style="width:200px" v-model="historyFilter" @input="filterHistory" :placeholder="$t('Please enter the filter key...')"/>
                <el-button icon="Refresh" @click="getHistory">{{ $t('Refresh List') }}</el-button>
              </el-space>
            </template>
            <el-table height="calc(100vh - 340px)" :data="filteredHistoryList" :empty-text="$t('No device history')">
              <el-table-column prop="devid" :label="$t('Device ID')" width="180" show-overflow-tooltip />
              <el-table-column prop="group" :label="$t('Group')" width="130" show-overflow-tooltip />
              <el-table-column prop="description" :label="$t('Description')" show-overflow-tooltip min-width="220" />
              <el-table-column prop="note" :label="$t('Note')" show-overflow-tooltip min-width="180" />
              <el-table-column :label="$t('Last Online')" width="190">
                <template #default="{ row }">
                  <span class="time-cell">{{ row.last_online }}</span>
                </template>
              </el-table-column>
              <el-table-column :label="$t('First Seen')" width="190">
                <template #default="{ row }">
                  <span class="time-cell">{{ row.first_seen }}</span>
                </template>
              </el-table-column>
              <el-table-column v-if="currentRole === 'admin'" width="80">
                <template #default="{ row }">
                  <el-popconfirm :title="$t('Confirm delete?')" @confirm="deleteHistory(row)">
                    <template #reference>
                      <el-button type="danger" size="small" icon="Delete" circle />
                    </template>
                  </el-popconfirm>
                </template>
              </el-table-column>
            </el-table>
          </el-card>
        </el-tab-pane>
      </el-tabs>
    </el-main>
    <RttyCmd ref="rttyCmd" :selection="selection"/>
    <RttyWeb v-model="web.modal" :dev="web.dev"/>

    <!-- Note edit dialog -->
    <el-dialog v-model="noteDialog.visible" :title="$t('Edit Note')" width="500px">
      <el-input v-model="noteDialog.note" type="textarea" :rows="3" :placeholder="$t('Enter device note...')" />
      <template #footer>
        <el-button @click="noteDialog.visible = false">{{ $t('Cancel') }}</el-button>
        <el-button type="primary" @click="saveNote">{{ $t('OK') }}</el-button>
      </template>
    </el-dialog>
  </el-container>
</template>

<script setup>
import { ref, reactive, computed, onMounted, useTemplateRef } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { InternetExplorer as IEIcon } from '@vicons/fa'
import { Terminal as TerminalIcon } from '@vicons/ionicons5'
import { Edit as EditIcon, User as UserIcon, Lock as LockIcon, Unlock as UnlockIcon } from '@element-plus/icons-vue'
import LanguageSelect from '../components/LanguageSelect.vue'
import RttyCmd from '../components/RttyCmd.vue'
import { commandQueue, deviceListQueue } from '../commandSupport'
import RttyWeb from '../components/RttyWeb.vue'
import axios from 'axios'
import { ElMessage } from 'element-plus'

const { t } = useI18n()
const router = useRouter()

const rttyCmd = useTemplateRef('rttyCmd')

const ALL_GROUPS = '\0all'
const group = ref(ALL_GROUPS)
const deviceTable = useTemplateRef('deviceTable')
const deviceKey = (device) => JSON.stringify([device.group || '', device.id])
const selectedGroupCount = computed(() => new Set(selection.value.map(item => item.group || '')).size)
const groups = ref([])
const filterString = ref('')
const loading = ref(true)
const devlists = ref([])
const filteredDevices = ref([])
const selection = ref([])
const currentPage = ref(1)
const pageSize = ref(10)
const activeTab = ref('online')
const web = reactive({
  modal: false,
  dev: null
})

// User info
const currentUser = ref(sessionStorage.getItem('username') || 'admin')
const currentRole = ref(sessionStorage.getItem('role') || 'admin')

// Note dialog
const noteDialog = reactive({
  visible: false,
  devid: '',
  group: '',
  note: ''
})

// Device history
const historyList = ref([])
const filteredHistoryList = ref([])
const historyFilter = ref('')

const pagedevlists = computed(() => {
  return filteredDevices.value.slice((currentPage.value - 1) * pageSize.value, currentPage.value * pageSize.value)
})

const formatTime = (t) => {
  let ts = t || 0
  let tm = 0
  let th = 0
  let td = 0

  if (ts > 59) {
    tm = Math.floor(ts / 60)
    ts = ts % 60
  }

  if (tm > 59) {
    th = Math.floor(tm / 60)
    tm = tm % 60
  }

  if (th > 23) {
    td = Math.floor(th / 24)
    th = th % 24
  }

  let s = ''

  if (td > 0)
    s = `${td}d `

  return s + `${th}h ${tm}m ${ts}s`
}

const handleLogout = () => {
  commandQueue.clear(new Error(t('cmd.cancelled')))
  axios.get('/signout').then(() => {
    sessionStorage.removeItem('username')
    sessionStorage.removeItem('role')
    router.push('/login')
  })
}

const clearSelection = () => {
  deviceTable.value?.clearSelection()
  selection.value = []
}

const selectAllMatching = () => {
  filteredDevices.value.forEach(device => deviceTable.value?.toggleRowSelection(device, true))
}

const handleSearch = () => {
  clearSelection()
  currentPage.value = 1
  filteredDevices.value = devlists.value.filter((d) => {
    const filterStr = filterString.value.toLowerCase()
    return d.id.toLowerCase().indexOf(filterStr) > -1 ||
           (d.group || '').toLowerCase().includes(filterStr) ||
           (d.description || '').toLowerCase().indexOf(filterStr) > -1 ||
           (d.note || '').toLowerCase().indexOf(filterStr) > -1
  })
}

const handleLoadError = (error) => {
  if (error.response?.status === 401) {
    commandQueue.clear(new Error(t('cmd.sessionExpired')))
    router.push('/login')
  } else {
    ElMessage.error(t('devices.loadFailed'))
  }
}
const getGroups = async() => {
  const request = ++devicesRequest
  loading.value = true
  clearSelection()
  try {
    const { data } = await axios.get('/groups', { timeout: 15000 })
    if (request !== devicesRequest) return
    groups.value = data
    if (group.value !== ALL_GROUPS && !groups.value.includes(group.value)) group.value = ALL_GROUPS
    await getDevices()
  } catch (error) {
    if (request !== devicesRequest) return
    groups.value = []
    devlists.value = []
    handleSearch()
    loading.value = false
    handleLoadError(error)
  }
}

let devicesRequest = 0
const getDevices = async() => {
  const request = ++devicesRequest
  loading.value = true
  clearSelection()
  try {
    // /groups is permission-filtered; /devs also enforces each group's permissions.
    const scope = group.value === ALL_GROUPS ? groups.value : [group.value]
    const responses = await Promise.all(scope.map(value => deviceListQueue.run(() => {
      if (request !== devicesRequest) return { data: [] }
      return axios.get('/devs', { params: { group: value }, timeout: 15000 })
    })))
    if (request !== devicesRequest) return
    devlists.value = responses.flatMap(response => response.data)
    handleSearch()
  } catch (error) {
    if (request !== devicesRequest) return
    devlists.value = []
    handleSearch()
    handleLoadError(error)
  } finally {
    if (request === devicesRequest) loading.value = false
  }
}

const changeGroup = () => {
  getDevices()
  getHistory()
}

const handleRefresh = () => {
  loading.value = true
  setTimeout(() => getGroups(), 500)
}

const handleSelection = (sel) => selection.value = sel

const connectDevice = (device) => {
  let url = `/rtty/${encodeURIComponent(device.id)}`
  if (device.group)
    url += `?group=${encodeURIComponent(device.group)}`
  window.open(url)
}

const connectDeviceWeb = (dev) => {
  web.dev = dev
  web.modal = true
}

const showCmdForm = () => rttyCmd.value.showCmdForm()

const goAdmin = () => router.push('/admin')

// Note management
const editNote = (row) => {
  noteDialog.devid = row.id
  noteDialog.group = row.group || ''
  noteDialog.note = row.note || ''
  noteDialog.visible = true
}

const saveNote = () => {
  axios.put(`/dev/${encodeURIComponent(noteDialog.devid)}/note`, { note: noteDialog.note }, { params: { group: noteDialog.group } }).then(() => {
    // Update local data
    const dev = devlists.value.find(d => d.id === noteDialog.devid && (d.group || '') === noteDialog.group)
    if (dev) dev.note = noteDialog.note
    handleSearch()
    noteDialog.visible = false
  }).catch(() => {
    ElMessage.error(t('Failed to save note'))
  })
}

// Device history
let historyRequest = 0
const getHistory = () => {
  const request = ++historyRequest
  const params = group.value !== ALL_GROUPS ? { group: group.value } : {}
  axios.get('/device-history', { params, timeout: 15000 }).then(res => {
    if (request !== historyRequest) return
    historyList.value = res.data || []
    filterHistory()
  }).catch(error => {
    if (request !== historyRequest) return
    historyList.value = []
    filterHistory()
    handleLoadError(error)
  })
}

const filterHistory = () => {
  const filter = historyFilter.value.toLowerCase()
  if (!filter) {
    filteredHistoryList.value = historyList.value
    return
  }
  filteredHistoryList.value = historyList.value.filter(h =>
    h.devid.toLowerCase().includes(filter) ||
    (h.description || '').toLowerCase().includes(filter) ||
    (h.note || '').toLowerCase().includes(filter) ||
    (h.group || '').toLowerCase().includes(filter)
  )
}

const deleteHistory = (device) => {
  axios.delete(`/device-history/${encodeURIComponent(device.devid)}`, { params: { group: device.group || '' } }).then(() => {
    getHistory()
  }).catch(() => {
    ElMessage.error(t('Delete failed'))
  })
}

onMounted(() => {
  // Refresh user info from /alive
  axios.get('/alive').then(res => {
    if (res.data) {
      currentUser.value = res.data.username || 'admin'
      currentRole.value = res.data.role || 'admin'
      sessionStorage.setItem('username', currentUser.value)
      sessionStorage.setItem('role', currentRole.value)
    }
  })

  getGroups()
  getHistory()
})
</script>

<style scoped>
.header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
  height: auto;
  min-height: 60px;
  padding-top: 8px;
  padding-bottom: 8px;
}

.user-badge {
  display: inline-flex;
  align-items: center;
  white-space: nowrap;
  color: var(--rttys-text-secondary);
  font-size: 14px;
}

.device-count {
  white-space: nowrap;
  color: var(--rttys-accent);
  font-size: 18px;
  font-weight: 600;
}

.selection-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
  margin-bottom: 12px;
  font-size: 14px;
}

.pagination {
  display: flex;
  justify-content: center;
  margin-top: 8px;
}

.time-cell {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}

.dev-id-cell {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  max-width: 100%;
}

.dev-id-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tls-on {
  flex-shrink: 0;
  color: #67c23a;
}

.tls-off {
  flex-shrink: 0;
  color: #909399;
}

.note-cell {
  display: flex;
  align-items: center;
  min-width: 0;
  max-width: 100%;
  cursor: pointer;
  gap: 4px;
}

.note-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.note-cell:hover .note-edit-icon {
  opacity: 1;
}

.note-edit-icon {
  flex-shrink: 0;
  opacity: 0;
  transition: opacity 0.2s;
  color: var(--rttys-accent, #5b8def);
  font-size: 14px;
}

.note-placeholder {
  color: var(--rttys-text-secondary, #9a9cb8);
  font-style: italic;
  font-size: 12px;
}
</style>
