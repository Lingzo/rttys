<template>
  <el-container>
    <el-header class="header">
      <el-space>
        <el-button type="primary" icon="Back" @click="goHome">{{ $t('Back to Home') }}</el-button>
        <h3 style="margin: 0">{{ $t('User Management') }}</h3>
      </el-space>
      <el-space>
        <el-button type="info" icon="Upload" :loading="restoreLoading" @click="fileInput.click()">{{ $t('Restore') }}</el-button>
        <el-button type="warning" icon="Download" :loading="backupLoading" @click="downloadBackup">{{ $t('Backup') }}</el-button>
        <el-button icon="Document" @click="router.push('/audit-log')">{{ $t('Audit Logs') }}</el-button>
        <el-button v-if="activeTab === 'users'" type="success" icon="Plus" @click="showCreateDialog">{{ $t('Create User') }}</el-button>
        <el-button v-else-if="activeTab === 'tokens'" type="success" icon="Plus" @click="showTokenDialog">{{ $t('Add Token') }}</el-button>
      </el-space>
    </el-header>
    <el-main>
      <el-card>
        <el-tabs v-model="activeTab">
          <el-tab-pane :label="$t('Users')" name="users">
            <el-table :data="users" :empty-text="$t('No users')">
              <el-table-column prop="username" :label="$t('Username')" width="200" />
              <el-table-column :label="$t('Role')" width="120">
                <template #default="{ row }">
                  <el-tag :type="row.role === 'admin' ? 'danger' : 'primary'">{{ row.role }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column :label="$t('Status')" width="120">
                <template #default="{ row }">
                  <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? $t('Enabled') : $t('Disabled') }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column :label="$t('Allowed Groups')" min-width="200">
                <template #default="{ row }">
                  <template v-if="row.role === 'admin'">
                    <el-tag type="warning" size="small">{{ $t('All Groups') }}</el-tag>
                  </template>
                  <template v-else-if="row.groups && row.groups.length">
                    <el-tag v-for="g in row.groups" :key="g" size="small" style="margin-right: 4px">
                      {{ g || $t('ungrouped') }}
                    </el-tag>
                  </template>
                  <template v-else>
                    <span style="color: var(--el-text-color-placeholder)">{{ $t('No groups assigned') }}</span>
                  </template>
                </template>
              </el-table-column>
              <el-table-column prop="created_at" :label="$t('Created At')" width="180" />
              <el-table-column :label="$t('Actions')" width="200" fixed="right">
                <template #default="{ row }">
                  <template v-if="row.username !== 'admin'">
                    <el-button type="primary" size="small" @click="showEditDialog(row)">{{ $t('Edit') }}</el-button>
                    <el-popconfirm :title="$t('Confirm delete?')" @confirm="deleteUser(row.id)">
                      <template #reference>
                        <el-button type="danger" size="small">{{ $t('Delete') }}</el-button>
                      </template>
                    </el-popconfirm>
                  </template>
                  <template v-else>
                    <el-tag type="info" size="small">{{ $t('System Admin') }}</el-tag>
                  </template>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane :label="$t('Group Tokens')" name="tokens">
            <el-table :data="groupTokens" :empty-text="$t('No tokens configured')">
              <el-table-column :label="$t('Group Name')">
                <template #default="{ row }">
                  <span v-if="row.group">{{ row.group }}</span>
                  <span v-else style="color: var(--el-text-color-placeholder)">{{ $t('ungrouped') }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="token" :label="$t('Token')" />
              <el-table-column :label="$t('Actions')" width="300" fixed="right">
                <template #default="{ row }">
                  <el-button type="success" size="small" @click="copyInstallCmd(row)">{{ $t('Copy Install Cmd') }}</el-button>
                  <el-button type="primary" size="small" @click="editToken(row)">{{ $t('Edit') }}</el-button>
                  <el-popconfirm :title="$t('Confirm delete?')" @confirm="deleteToken(row.group)">
                    <template #reference>
                      <el-button type="danger" size="small">{{ $t('Delete') }}</el-button>
                    </template>
                  </el-popconfirm>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
        </el-tabs>
      </el-card>
    </el-main>

    <!-- Create/Edit User Dialog -->
    <el-dialog v-model="dialog.visible" :title="dialog.isEdit ? $t('Edit User') : $t('Create User')" width="500px">
      <el-form :model="dialog.form" label-width="120px">
        <el-form-item :label="$t('Username')">
          <el-input v-model="dialog.form.username" :disabled="dialog.isEdit" :placeholder="$t('Enter username...')" />
        </el-form-item>
        <el-form-item :label="$t('Password')">
          <el-input v-model="dialog.form.password" type="password" show-password
            :placeholder="dialog.isEdit ? $t('Leave empty to keep unchanged') : $t('Enter password...')" />
        </el-form-item>
        <el-form-item :label="$t('Role')">
          <el-radio-group v-model="dialog.form.role">
            <el-radio value="user">{{ $t('User') }}</el-radio>
            <el-radio value="admin">{{ $t('Admin') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('Status')">
          <el-switch v-model="dialog.form.enabled" :active-text="$t('Enabled')" :inactive-text="$t('Disabled')" />
        </el-form-item>
        <el-form-item v-if="dialog.form.role === 'user'" :label="$t('Allowed Groups')">
          <el-select v-model="dialog.form.groups" multiple filterable allow-create :placeholder="$t('Select or enter groups')" style="width: 100%">
            <el-option v-for="g in availableGroups" :key="g" :label="g || $t('ungrouped')" :value="g" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog.visible = false">{{ $t('Cancel') }}</el-button>
        <el-button type="primary" :loading="dialog.loading" @click="submitUser">{{ $t('OK') }}</el-button>
      </template>
    </el-dialog>
    <!-- Token Dialog -->
    <el-dialog v-model="tokenDialog.visible" :title="tokenDialog.isEdit ? $t('Edit Token') : $t('Add Token')" width="500px">
      <el-form :model="tokenDialog.form" label-width="120px">
        <el-form-item :label="$t('Group Name')">
          <el-input v-model="tokenDialog.form.group" :disabled="tokenDialog.isEdit" :placeholder="$t('Enter group name...')" />
        </el-form-item>
        <el-form-item :label="$t('Token')">
          <div style="display: flex; gap: 8px; width: 100%">
            <el-input v-model="tokenDialog.form.token" :placeholder="$t('Enter token...')" style="flex: 1" />
            <el-button @click="generateNewToken">{{ $t('Generate') }}</el-button>
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="tokenDialog.visible = false">{{ $t('Cancel') }}</el-button>
        <el-button type="primary" :loading="tokenDialog.loading" @click="submitToken">{{ $t('OK') }}</el-button>
      </template>
    </el-dialog>
    <input ref="fileInput" type="file" accept=".json" style="display: none" @change="handleRestoreFileSelect">
  </el-container>
</template>

<script setup>
import { ref, reactive, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import useClipboard from 'vue-clipboard3'
import axios from 'axios'

const { t } = useI18n()
const router = useRouter()
const { toClipboard } = useClipboard()

const activeTab = ref('users')
const users = ref([])
const availableGroups = ref([])
const groupTokens = ref([])
const backupLoading = ref(false)
const restoreLoading = ref(false)
const fileInput = ref(null)

const dialog = reactive({
  visible: false,
  isEdit: false,
  loading: false,
  editId: null,
  form: {
    username: '',
    password: '',
    role: 'user',
    enabled: true,
    groups: []
  }
})

const goHome = () => router.push('/')

const getUsers = () => {
  axios.get('/users').then(res => {
    users.value = res.data || []
  }).catch(() => {
    ElMessage.error(t('Failed to load users'))
  })
}

const getGroups = () => {
  axios.get('/groups').then(res => {
    availableGroups.value = res.data || []
  })
}

const getGroupTokens = () => {
  axios.get('/group-tokens').then(res => {
    const tokensMap = res.data || {}
    groupTokens.value = Object.entries(tokensMap).map(([group, token]) => ({ group, token }))
  }).catch(() => {
    ElMessage.error(t('Failed to load tokens'))
  })
}

const downloadBackup = () => {
  backupLoading.value = true
  axios.get('/backup', { responseType: 'blob' }).then(res => {
    const disposition = res.headers['content-disposition']
    let filename = 'rttys-backup.json'
    if (disposition && disposition.includes('filename=')) {
      const match = disposition.match(/filename=(.+)/)
      if (match && match.length > 1) {
        filename = match[1].replace(/["']/g, '')
      }
    }
    const url = window.URL.createObjectURL(new Blob([res.data]))
    const link = document.createElement('a')
    link.href = url
    link.setAttribute('download', filename)
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    window.URL.revokeObjectURL(url)
  }).catch(() => {
    ElMessage.error(t('Backup failed'))
  }).finally(() => {
    backupLoading.value = false
  })
}

const handleRestoreFileSelect = (event) => {
  const file = event.target.files[0]
  if (!file) return

  ElMessageBox.confirm(
    t('Restore confirm message'),
    t('Confirm Restore'),
    {
      confirmButtonText: t('OK'),
      cancelButtonText: t('Cancel'),
      type: 'warning'
    }
  ).then(() => {
    restoreLoading.value = true
    const formData = new FormData()
    formData.append('file', file)

    axios.post('/restore', formData, {
      headers: { 'Content-Type': 'multipart/form-data' }
    }).then(res => {
      const { users: u = 0, device_notes: n = 0, device_history: h = 0, group_tokens: t_count = 0 } = res.data?.restored || {}
      ElMessage.success(`${t('Restore success')}: ${u} users, ${n} notes, ${h} history, ${t_count} tokens`)
      getUsers()
      getGroups()
      getGroupTokens()
    }).catch(err => {
      ElMessage.error(err.response?.data?.error || t('Restore failed'))
    }).finally(() => {
      restoreLoading.value = false
      if (fileInput.value) {
        fileInput.value.value = ''
      }
    })
  }).catch(() => {
    if (fileInput.value) {
      fileInput.value.value = ''
    }
  })
}

const tokenDialog = reactive({
  visible: false,
  isEdit: false,
  loading: false,
  form: {
    group: '',
    token: ''
  }
})

function generateToken() {
  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, c => {
    const r = Math.random() * 16 | 0
    return (c === 'x' ? r : (r & 0x3 | 0x8)).toString(16)
  })
}

const generateNewToken = () => {
  tokenDialog.form.token = generateToken()
}

const showTokenDialog = () => {
  tokenDialog.isEdit = false
  tokenDialog.form = { group: '', token: '' }
  tokenDialog.visible = true
}

const shellQuote = (value) => `'${String(value).replace(/'/g, '\'\\\'\'')}'`

const copyInstallCmd = (row) => {
  const origin = window.location.origin
  const args = []
  if (row.group) args.push(`-g ${shellQuote(row.group)}`)
  if (row.token) args.push(`-t ${shellQuote(row.token)}`)
  const suffix = args.length ? ` -s -- ${args.join(' ')}` : ''
  const cmd = `curl -fsSL ${shellQuote(`${origin}/install.sh`)} | sudo sh${suffix}`
  toClipboard(cmd).then(() => {
    ElMessage.success(t('Install command copied'))
  }).catch(() => {
    ElMessage.error(t('Copy failed'))
  })
}

const editToken = (row) => {
  tokenDialog.isEdit = true
  tokenDialog.form = { group: row.group, token: row.token }
  tokenDialog.visible = true
}

const submitToken = () => {
  if (!tokenDialog.form.token) return

  tokenDialog.loading = true
  const groupPath = tokenDialog.form.group ? `/${tokenDialog.form.group}` : ''

  axios.put(`/group-tokens${groupPath}`, { token: tokenDialog.form.token }).then(() => {
    ElMessage.success(t('Token saved'))
    tokenDialog.visible = false
    getGroupTokens()
  }).catch((err) => {
    ElMessage.error(err.response?.data?.error || t('Save failed'))
  }).finally(() => {
    tokenDialog.loading = false
  })
}

const deleteToken = (group) => {
  const groupPath = group ? `/${group}` : ''
  axios.delete(`/group-tokens${groupPath}`).then(() => {
    ElMessage.success(t('Token deleted'))
    getGroupTokens()
  }).catch((err) => {
    ElMessage.error(err.response?.data?.error || t('Delete failed'))
  })
}

const showCreateDialog = () => {
  dialog.isEdit = false
  dialog.editId = null
  dialog.form = {
    username: '',
    password: '',
    role: 'user',
    enabled: true,
    groups: []
  }
  dialog.visible = true
}

const showEditDialog = (user) => {
  dialog.isEdit = true
  dialog.editId = user.id
  dialog.form = {
    username: user.username,
    password: '',
    role: user.role,
    enabled: user.enabled,
    groups: user.groups || []
  }
  dialog.visible = true
}

const submitUser = () => {
  if (!dialog.isEdit && (!dialog.form.username || !dialog.form.password)) {
    ElMessage.warning(t('username and password are required'))
    return
  }

  dialog.loading = true

  if (dialog.isEdit) {
    const data = {
      role: dialog.form.role,
      enabled: dialog.form.enabled,
      groups: dialog.form.groups
    }
    if (dialog.form.password) {
      data.password = dialog.form.password
    }

    axios.put(`/users/${dialog.editId}`, data).then(() => {
      ElMessage.success(t('User updated'))
      dialog.visible = false
      getUsers()
    }).catch((err) => {
      ElMessage.error(err.response?.data?.error || t('Update failed'))
    }).finally(() => {
      dialog.loading = false
    })
  } else {
    axios.post('/users', dialog.form).then(() => {
      ElMessage.success(t('User created'))
      dialog.visible = false
      getUsers()
    }).catch((err) => {
      ElMessage.error(err.response?.data?.error || t('Create failed'))
    }).finally(() => {
      dialog.loading = false
    })
  }
}

const deleteUser = (id) => {
  axios.delete(`/users/${id}`).then(() => {
    ElMessage.success(t('Deleted'))
    getUsers()
  }).catch((err) => {
    ElMessage.error(err.response?.data?.error || t('Delete failed'))
  })
}

onMounted(() => {
  // Check admin permission
  const role = sessionStorage.getItem('role')
  if (role !== 'admin') {
    router.push('/')
    return
  }
  getUsers()
  getGroups()
  getGroupTokens()
})
</script>

<style scoped>
.header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
