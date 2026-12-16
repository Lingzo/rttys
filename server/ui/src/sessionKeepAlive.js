// Keep an open management tab logged in, even while it is in the background.
// Browsers may freeze background timers; focus/visibility/online checks handle
// recovery without treating a temporary network error as a logout.
export function startSessionKeepAlive({
  request,
  onExpired,
  windowTarget = window,
  documentTarget = document,
  setIntervalFn = setInterval,
  clearIntervalFn = clearInterval
}) {
  let stopped = false
  let pending = false
  let controller
  const stop = () => {
    if (stopped) return
    stopped = true
    clearIntervalFn(timer)
    windowTarget.removeEventListener('focus', check)
    windowTarget.removeEventListener('online', check)
    documentTarget.removeEventListener('visibilitychange', onVisibility)
    controller?.abort()
  }
  const check = async() => {
    if (stopped || pending) return
    pending = true
    controller = new AbortController()
    try {
      await request({ signal: controller.signal, timeout: 15000 })
    } catch (error) {
      if (!stopped && error.response?.status === 401) {
        stop()
        onExpired()
      }
    } finally {
      pending = false
    }
  }
  const onVisibility = () => {
    if (documentTarget.visibilityState === 'visible') check()
  }
  const timer = setIntervalFn(check, 60000)
  windowTarget.addEventListener('focus', check)
  windowTarget.addEventListener('online', check)
  documentTarget.addEventListener('visibilitychange', onVisibility)
  check()
  return stop
}
