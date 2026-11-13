<template>
  <el-container>
    <el-header class="header">
      <el-space>
        <el-button type="primary" icon="Back" @click="goHome">{{ $t('Back to Home') }}</el-button>
        <h3 style="margin: 0">{{ $t('Audit Logs') }}</h3>
      </el-space>
    </el-header>
    <el-main>
      <el-card>
        <el-form :inline="true" class="filter-form" @submit.prevent="search">
          <el-form-item :label="$t('Action')">
            <el-select v-model="filter.action" clearable :placeholder="$t('All Actions')" style="width: 140px">
              <el-option value="login" :label="$t('audit.login')" />
              <el-option value="logout" :label="$t('audit.logout')" />
              <el-option value="cmd" :label="$t('audit.cmd')" />
            </el-select>
          </el-form-item>
          <el-form-item :label="$t('Username')">
            <el-input v-model="filter.username" clearable :placeholder="$t('Filter by username...')" style="width: 160px" />
          </el-form-item>
          <el-form-item :label="$t('Device ID')">
            <el-input v-model="filter.devid" clearable :placeholder="$t('Filter by device...')" style="width: 160px" />
          </el-form-item>
          <el-form-item :label="$t('Time Range')">
            <el-date-picker
              v-model="timeRange"
              type="datetimerange"
              :range-separator="$t('To')"
              :start-placeholder="$t('Start time')"
              :end-placeholder="$t('End time')"
              value-format="YYYY-MM-DD HH:mm:ss"
              style="width: 360px"
            />
          </el-form-item>
          <el-form-item>
            <el-button type="primary" icon="Search" native-type="submit" @click="search">{{ $t('Search') }}</el-button>
            <el-button icon="Refresh" @click="resetFilter">{{ $t('Reset') }}</el-button>
          </el-form-item>
        </el-form>

        <el-table :data="logs" :empty-text="$t('No audit logs')" v-loading="loading">
          <el-table-column prop="timestamp" :label="$t('Time')" width="180" />
          <el-table-column :label="$t('Action')" width="100">
            <template #default="{ row }">
              <el-tag :type="actionTagType(row.action)" size="small">{{ $t('audit.' + row.action) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="username" :label="$t('Username')" width="160" />
          <el-table-column prop="group" :label="$t('Group')" width="120" />
          <el-table-column prop="devid" :label="$t('Device ID')" width="200">
            <template #default="{ row }">
              <span>{{ row.devid || '-' }}</span>
            </template>
          </el-table-column>
          <el-table-column prop="ip" :label="$t('IP Address')" width="140" />
          <el-table-column prop="detail" :label="$t('Detail')" min-width="240">
            <template #default="{ row }">
              <template v-if="row.action !== 'cmd'">
                <span>{{ row.detail || '-' }}</span>
              </template>
              <template v-else>
                <CmdDetail :detail="row.detail" />
              </template>
            </template>
          </el-table-column>
        </el-table>

        <div class="pagination">
          <el-pagination
            v-model:current-page="page"
            v-model:page-size="pageSize"
            :total="total"
            :page-sizes="[20, 50, 100]"
            layout="total, sizes, prev, pager, next"
            @current-change="fetchLogs"
            @size-change="fetchLogs"
          />
        </div>
      </el-card>
    </el-main>
  </el-container>
</template>

<script setup>
import { ref, reactive, onMounted, h } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import axios from 'axios'

const { t } = useI18n()
const router = useRouter()

const logs = ref([])
const total = ref(0)
const loading = ref(false)
const page = ref(1)
const pageSize = ref(20)
const timeRange = ref(null)

const filter = reactive({
  action: '',
  username: '',
  devid: ''
})

const goHome = () => router.push('/')

const actionTagType = (action) => {
  if (action === 'login') return 'success'
  if (action === 'logout') return 'info'
  if (action === 'cmd') return 'warning'
  return ''
}

const CmdDetail = {
  props: ['detail'],
  setup(props) {
    const { t } = useI18n()

    const parsed = (() => {
      try { return JSON.parse(props.detail) } catch { return null }
    })()

    const cmd = parsed?.cmd ?? props.detail ?? ''
    const stdout = parsed?.stdout ?? ''
    const stderr = parsed?.stderr ?? ''
    const hasOutput = stdout.trim().length > 0 || stderr.trim().length > 0
    const outputText = [
      stdout.trim() ? 'stdout:\n' + stdout : '',
      stderr.trim() ? 'stderr:\n' + stderr : ''
    ].filter(Boolean).join('\n')
    const isShort = outputText.length <= 128

    const openRaw = () => {
      const w = window.open('', '_blank')
      const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
      w.document.write(`<html><head><title>Command Output</title>
        <style>body{font-family:monospace;white-space:pre-wrap;padding:16px;line-height:1.5}
        h4{margin:0 0 4px}</style></head><body>
        <h4>$ ${esc(cmd)}</h4>
        ${stdout.trim() ? '<h4>stdout:</h4>' + esc(stdout) : ''}
        ${stderr.trim() ? '<h4>stderr:</h4>' + esc(stderr) : ''}
        </body></html>`)
      w.document.close()
    }

    return () => {
      if (!hasOutput) {
        return h('span', cmd)
      }
      if (isShort) {
        const parts = [h('span', { style: 'font-weight:500' }, cmd + ' → ')]
        if (stdout.trim()) parts.push(h('span', { style: 'color:var(--el-text-color-regular)' }, stdout.trim()))
        if (stdout.trim() && stderr.trim()) parts.push(h('span', { style: 'color:var(--el-color-danger);margin-left:6px' }, '⚠ ' + stderr.trim()))
        else if (stderr.trim()) parts.push(h('span', { style: 'color:var(--el-color-danger)' }, '⚠ ' + stderr.trim()))
        return h('span', parts)
      }
      return h('span', [
        h('span', { style: 'font-weight:500;margin-right:6px' }, cmd),
        h('a', { style: 'color:var(--el-color-primary);cursor:pointer', onClick: openRaw }, t('View Output'))
      ])
    }
  }
}

const fetchLogs = () => {
  loading.value = true
  const params = {
    page: page.value,
    page_size: pageSize.value,
    username: filter.username,
    action: filter.action,
    devid: filter.devid
  }
  if (timeRange.value && timeRange.value.length === 2) {
    params.start_time = timeRange.value[0]
    params.end_time = timeRange.value[1]
  }
  axios.get('/audit-logs', { params }).then(res => {
    logs.value = res.data?.list || []
    total.value = res.data?.total || 0
  }).catch(() => {
    ElMessage.error(t('Failed to load audit logs'))
  }).finally(() => {
    loading.value = false
  })
}

const search = () => {
  page.value = 1
  fetchLogs()
}

const resetFilter = () => {
  filter.action = ''
  filter.username = ''
  filter.devid = ''
  timeRange.value = null
  page.value = 1
  fetchLogs()
}

onMounted(() => {
  const role = sessionStorage.getItem('role')
  if (role !== 'admin') {
    router.push('/')
    return
  }
  fetchLogs()
})
</script>

<style scoped>
.header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.filter-form {
  margin-bottom: 16px;
}
.pagination {
  margin-top: 16px;
  display: flex;
  justify-content: flex-end;
}
</style>
