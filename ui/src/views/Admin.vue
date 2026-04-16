<template>
  <el-container>
    <el-header class="header">
      <el-space>
        <el-button type="primary" icon="Back" @click="goHome">{{ $t('Back to Home') }}</el-button>
        <h3 style="margin: 0">{{ $t('User Management') }}</h3>
      </el-space>
      <el-space>
        <el-button icon="Document" @click="router.push('/audit-log')">{{ $t('Audit Logs') }}</el-button>
        <el-button type="success" icon="Plus" @click="showCreateDialog">{{ $t('Create User') }}</el-button>
      </el-space>
    </el-header>
    <el-main>
      <el-card>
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
  </el-container>
</template>

<script setup>
import { ref, reactive, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import axios from 'axios'

const { t } = useI18n()
const router = useRouter()

const users = ref([])
const availableGroups = ref([])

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
})
</script>

<style scoped>
.header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
