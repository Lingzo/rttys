<template>
  <div class="login-container">
    <LanguageSelect class="language-select" />
    <el-card class="login">
      <template #header>
        <div class="login-header">
          <el-icon size="20" style="margin-right: 8px"><Lock /></el-icon>
          {{ $t('Authorization Required') }}
        </div>
      </template>
      <el-form :model="formValue" size="large" @submit.prevent="handleSubmit">
        <el-form-item prop="username">
          <el-input autofocus v-model="formValue.username" prefix-icon="User" :placeholder="$t('Enter username...')"/>
        </el-form-item>
        <el-form-item prop="password">
          <el-input type="password" v-model="formValue.password" prefix-icon="Lock" :placeholder="$t('Enter password...')" show-password @keyup.enter="handleSubmit"/>
        </el-form-item>
        <el-form-item>
          <el-button type="primary" :loading="loading" @click="handleSubmit" class="login-button">{{ $t('Sign in') }}</el-button>
        </el-form-item>
      </el-form>
    </el-card>
  </div>
</template>

<script setup>
import LanguageSelect from '../components/LanguageSelect.vue'
import { ref, reactive } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ElMessage } from 'element-plus'
import axios from 'axios'

const { t } = useI18n()
const router = useRouter()

const loading = ref(false)
const formValue = reactive({
  username: '',
  password: ''
})

const handleSubmit = () => {
  if (!formValue.username || !formValue.password) {
    ElMessage.warning(t('username and password are required'))
    return
  }

  loading.value = true

  const params = {
    username: formValue.username,
    password: formValue.password
  }

  axios.post('/signin', params).then((res) => {
    sessionStorage.setItem('username', res.data.username)
    sessionStorage.setItem('role', res.data.role)
    router.push('/')
  }).catch(() => {
    ElMessage.error(t('Signin Fail! password wrong.'))
  }).finally(() => {
    loading.value = false
  })
}
</script>

<style scoped>
.language-select {
  position: absolute;
  top: 20px;
  right: 20px;
}

.login-container {
  display: flex;
  justify-content: center;
  align-items: center;
  min-height: 100vh;
}

.login {
  width: 420px;
  border-radius: 12px;
  box-shadow: 0 8px 32px rgba(0, 0, 0, 0.3);
}

.login-header {
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 16px;
  font-weight: 600;
}

.login-button {
  width: 100%;
}
</style>
