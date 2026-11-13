<template>
  <el-select class="language-selector" v-model="language" aria-label="Language / 语言" style="width: 120px" size="small">
    <el-option label="简体中文" value="zh-CN" />
    <el-option label="English" value="en" />
  </el-select>
</template>

<script setup>
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { setLanguage } from '../i18n'

const { locale } = useI18n({ useScope: 'global' })
const language = computed({ get: () => locale.value, set: setLanguage })
</script>
