/* SPDX-License-Identifier: MIT */
/*
 * Author: Jianhui Zhao <zhaojh329@gmail.com>
 */

import { createI18n } from 'vue-i18n'
import en from './en.json'
import zhCN from './zh-CN.json'
import { resolveLanguage, saveLanguage } from './language'

let storage
try {
  storage = window.localStorage
} catch {
  // Browser policies may disable access to localStorage entirely.
}

const i18n = createI18n({
  legacy: false,
  locale: resolveLanguage(storage, navigator.language),
  fallbackLocale: 'en',
  silentTranslationWarn: true,
  silentFallbackWarn: true,
  messages: {
    en,
    'zh-CN': zhCN
  }
})

export function setLanguage(language) {
  i18n.global.locale.value = saveLanguage(storage, language)
}

export default i18n
