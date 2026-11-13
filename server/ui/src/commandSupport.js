// A shared queue prevents separate batches from bypassing the concurrency bound.
export function createTaskQueue(limit) {
  if (!Number.isInteger(limit) || limit < 1) throw new Error('Invalid concurrency limit')
  let active = 0
  const waiting = []
  const pump = () => {
    while (active < limit && waiting.length) {
      const task = waiting.shift()
      active++
      Promise.resolve().then(task.work).then(task.resolve, task.reject).finally(() => {
        active--
        pump()
      })
    }
  }
  return {
    run(work) {
      return new Promise((resolve, reject) => {
        waiting.push({ work, resolve, reject })
        pump()
      })
    },
    clear(error) {
      waiting.splice(0).forEach(task => task.reject(error))
    }
  }
}

export const commandQueue = createTaskQueue(10)
export const deviceListQueue = createTaskQueue(4)

export function commandPayloadSize(username, script) {
  const fields = [username, 'sh', '-c', script]
  if (fields.some(value => value.includes('\0'))) throw new Error('NUL is not allowed')
  // 32-byte token + its terminator + the parameter count, plus four C strings.
  return 34 + fields.reduce((size, value) => size + new TextEncoder().encode(value).length + 1, 0)
}

export function persistHistory(storage, key, history) {
  let bytes = 0
  try {
    const serialized = JSON.stringify(history)
    // Browser Web Storage stores UTF-16 strings. This is an estimate, not its quota.
    bytes = serialized.length * 2
    storage.setItem(key, serialized)
    return { saved: true, bytes }
  } catch {
    // setItem is atomic; never remove the last successfully saved snapshot.
    return { saved: false, bytes }
  }
}
