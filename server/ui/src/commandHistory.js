import { ref, reactive, watch, effectScope } from 'vue'
import { persistHistory } from './commandSupport.js'

// Keep requests and persistence alive when the Home view is unmounted.
const stores = new Map()

export function useCommandHistory(t) {
  let storage
  let username = 'local'
  try {
    storage = window.sessionStorage
    username = storage.getItem('username') || 'local'
  } catch {
    // Disabled storage must not prevent executing commands or exporting results.
  }
  const storageKey = `rttys-command-history:${username}`
  if (stores.has(storageKey)) return stores.get(storageKey)
  const history = ref([])
  const dismissed = new Set()
  const dismissedKey = `${storageKey}:dismissed`
  try {
    for (const id of JSON.parse(storage?.getItem(dismissedKey) || '[]')) {
      if (typeof id === 'string') dismissed.add(id)
    }
  } catch { /* A missing dismissal cache does not prevent synchronization. */ }
  const dismiss = (runs) => {
    for (const run of runs) {
      for (const row of run.responses) if (row.jobId) dismissed.add(row.jobId)
    }
    while (dismissed.size > 512) dismissed.delete(dismissed.values().next().value)
    try { storage?.setItem(dismissedKey, JSON.stringify([...dismissed])) } catch { /* Keep in memory. */ }
  }
  try {
    const saved = JSON.parse(storage?.getItem(storageKey) || '[]')
    if (Array.isArray(saved)) {
      history.value = saved.filter(run => run && typeof run.id === 'string' && Array.isArray(run.responses) && typeof run.script === 'string')
      for (const run of history.value) {
        run.responses = run.responses.filter(response => response && typeof response === 'object')
        // Submitted jobs can be queried again; browser-only work is never replayed.
        for (const response of run.responses) {
          if (response.state === 'queued') {
            response.state = 'not_sent'
            response.msg = t('cmd.queueInterrupted')
          } else if (response.state === 'pending' && !response.jobId) {
            response.state = 'unknown'
            response.msg = t('cmd.interrupted')
          }
        }
      }
    }
  } catch {
    history.value = []
  }

  const persistence = reactive({ saved: false, failed: false, bytes: 0 })
  let timer
  const flush = () => {
    clearTimeout(timer)
    const result = persistHistory(storage, storageKey, history.value)
    Object.assign(persistence, result, { failed: !result.saved })
  }
  effectScope(true).run(() => watch(history, () => {
    persistence.saved = false
    clearTimeout(timer)
    timer = setTimeout(flush, 300)
  }, { deep: true }))
  // Flush before reload/closing; do not rely on the debounced callback firing.
  window.addEventListener('pagehide', flush)
  window.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') flush()
  })
  flush()
  const store = { history, persistence, flush, dismissed, dismiss }
  stores.set(storageKey, store)
  return store
}
