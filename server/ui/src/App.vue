<template>
  <el-config-provider :locale="locale">
    <router-view/>
  </el-config-provider>
</template>

<script setup>
import { locale } from './element-plus'
import { useI18n } from 'vue-i18n'
import { onUnmounted, watch, watchEffect } from 'vue'
import { useRouter } from 'vue-router'
import axios from 'axios'
import { startSessionKeepAlive } from './sessionKeepAlive'
import { commandQueue } from './commandSupport'

const { t, locale: language } = useI18n({ useScope: 'global' })
const router = useRouter()
let stopKeepAlive
let stopRouteWatch
let unmounted = false
let redirecting = false
const sessionExpired = () => {
  if (router.currentRoute.value.path === '/login' || redirecting) return
  redirecting = true
  stopKeepAlive?.()
  sessionStorage.removeItem('username')
  sessionStorage.removeItem('role')
  commandQueue.clear(new Error(t('cmd.sessionExpired')))
  router.replace('/login').finally(() => {
    redirecting = false
  })
}

// Handle expired sessions on all management API requests, not just device lists.
const interceptor = axios.interceptors.response.use(response => response, error => {
  if (error.response?.status === 401 && !error.config?.signal?.aborted) sessionExpired()
  return Promise.reject(error)
})
router.isReady().then(() => {
  if (unmounted) return
  stopRouteWatch = watch(() => router.currentRoute.value.path, path => {
    stopKeepAlive?.()
    if (path === '/login') return
    stopKeepAlive = startSessionKeepAlive({
      request: options => axios.get('/alive', options),
      onExpired: sessionExpired
    })
  }, { immediate: true })
})
onUnmounted(() => {
  unmounted = true
  stopRouteWatch?.()
  stopKeepAlive?.()
  axios.interceptors.response.eject(interceptor)
})

watchEffect(() => {
  document.title = t('app.title')
  document.documentElement.lang = language.value
})
</script>

<style>
  :root {
    --rttys-bg: #1a1c2e;
    --rttys-bg-light: #232640;
    --rttys-bg-card: #2a2d47;
    --rttys-border: #3a3d5c;
    --rttys-text: #e0e0e0;
    --rttys-text-secondary: #9a9cb8;
    --rttys-accent: #5b8def;
    --rttys-accent-hover: #7ba4f7;
  }

  html, body, #app {
    background-color: var(--rttys-bg);
    color: var(--rttys-text);
    margin: 0;
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif;
  }

  /* Element Plus dark overrides */
  .el-card {
    --el-card-bg-color: var(--rttys-bg-card);
    --el-card-border-color: var(--rttys-border);
    color: var(--rttys-text);
  }

  .el-card__header {
    border-bottom-color: var(--rttys-border);
    color: var(--rttys-text);
  }

  .el-table {
    --el-table-bg-color: var(--rttys-bg-card);
    --el-table-tr-bg-color: var(--rttys-bg-card);
    --el-table-header-bg-color: var(--rttys-bg-light);
    --el-table-row-hover-bg-color: rgba(91, 141, 239, 0.08);
    --el-table-border-color: var(--rttys-border);
    --el-table-text-color: var(--rttys-text);
    --el-table-header-text-color: var(--rttys-text-secondary);
    color: var(--rttys-text);
  }

  .el-table__empty-text {
    color: var(--rttys-text-secondary);
  }

  .el-input__wrapper {
    background-color: var(--rttys-bg-light);
    box-shadow: 0 0 0 1px var(--rttys-border) inset;
  }

  .el-input__wrapper:hover {
    box-shadow: 0 0 0 1px var(--rttys-accent) inset;
  }

  .el-input__inner {
    color: var(--rttys-text);
  }

  .el-input__inner::placeholder {
    color: var(--rttys-text-secondary);
  }

  .el-select__wrapper {
    background-color: var(--rttys-bg-light) !important;
    box-shadow: 0 0 0 1px var(--rttys-border) inset !important;
  }

  .el-select__wrapper:hover {
    box-shadow: 0 0 0 1px var(--rttys-accent) inset !important;
  }

  .el-dialog {
    --el-dialog-bg-color: var(--rttys-bg-card);
    --el-dialog-title-font-size: 16px;
    border: 1px solid var(--rttys-border);
    border-radius: 8px;
  }

  .el-dialog__header {
    border-bottom: 1px solid var(--rttys-border);
    padding-bottom: 12px;
  }

  .el-dialog__title {
    color: var(--rttys-text);
  }

  .el-dialog__footer {
    border-top: 1px solid var(--rttys-border);
    padding-top: 12px;
  }

  .el-form-item__label {
    color: var(--rttys-text-secondary) !important;
  }

  .el-tabs__item {
    color: var(--rttys-text-secondary);
  }

  .el-tabs__item.is-active {
    color: var(--rttys-accent);
  }

  .el-tabs__active-bar {
    background-color: var(--rttys-accent);
  }

  .el-tabs__nav-wrap::after {
    background-color: var(--rttys-border);
  }

  .el-pagination .el-pager li,
  .el-pagination button {
    background-color: var(--rttys-bg-light);
    color: var(--rttys-text-secondary);
  }

  .el-pagination .el-pager li.is-active {
    background-color: var(--rttys-accent);
    color: #fff;
  }

  .el-popconfirm__main {
    color: var(--rttys-text);
  }

  .el-radio__label {
    color: var(--rttys-text) !important;
  }

  .el-switch__label {
    color: var(--rttys-text-secondary) !important;
  }

  .el-switch__label.is-active {
    color: var(--rttys-text) !important;
  }

  .el-textarea__inner {
    background-color: var(--rttys-bg-light);
    color: var(--rttys-text);
    border-color: var(--rttys-border);
  }

  .el-divider {
    border-color: var(--rttys-border);
  }

  .rtty-loading div p {
    font-size: 1.5rem !important;
  }
</style>
