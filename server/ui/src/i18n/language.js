const supportedLanguages = ['en', 'zh-CN']
const languageKey = 'rttys.language'

export function resolveLanguage(storage, browserLanguage = 'en') {
  try {
    const saved = storage?.getItem(languageKey)
    if (supportedLanguages.includes(saved)) return saved
  } catch {
    // Private browsing/storage policies must not block rendering.
  }
  return /^zh(?:-|$)/i.test(browserLanguage) ? 'zh-CN' : 'en'
}

export function saveLanguage(storage, language) {
  if (!supportedLanguages.includes(language)) throw new Error('Unsupported language')
  try {
    storage?.setItem(languageKey, language)
  } catch {
    // Keep the current page usable even when persistence is unavailable.
  }
  return language
}
