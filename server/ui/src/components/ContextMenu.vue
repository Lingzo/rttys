<template>
  <Teleport to="body">
    <div
      v-if="model"
      ref="content"
      class="terminal-context-menu"
      role="menu"
      :style="{ top: axis.y + 'px', left: axis.x + 'px' }"
      @mousedown.prevent
      @contextmenu.prevent
    >
      <template v-for="(item, index) in menus" :key="item.name">
        <hr v-if="index > 0 && item.separator" class="menu-separator" />
        <button
          type="button"
          class="menu-item"
          role="menuitem"
          tabindex="-1"
          :disabled="item.disabled"
          :class="{ 'is-danger': item.danger }"
          :style="{ 'text-decoration': item.underline ? 'underline' : 'none' }"
          @click="onMenuClick(item.name)"
        >
          <span class="menu-caption">{{ item.caption || item.name }}</span>
          <span v-if="item.shortcut" class="menu-shortcut">{{ item.shortcut }}</span>
        </button>
      </template>
    </div>
  </Teleport>
</template>

<script setup>
import { ref, reactive, watch, nextTick, onBeforeUnmount } from 'vue'

defineProps({
  menus: Array
})

const model = defineModel()
const emit = defineEmits(['click'])
const content = ref(null)
const axis = reactive({ x: 0, y: 0 })
let returnFocus = null

const close = (e) => {
  if (content.value?.contains(e.target)) return
  model.value = null
}

const dismiss = (restoreFocus = false) => {
  model.value = null
  if (restoreFocus === true && returnFocus?.isConnected) {
    returnFocus.focus({ preventScroll: true })
  }
}

const onKeydown = (e) => {
  if (!content.value?.contains(e.target)) return
  const items = Array.from(content.value.querySelectorAll('.menu-item:not(:disabled)'))
  const current = items.indexOf(document.activeElement)
  let next = null
  if (e.key === 'Escape' || e.key === 'Tab') {
    dismiss(true)
  } else if (e.key === 'ArrowDown') {
    next = (current + 1) % items.length
  } else if (e.key === 'ArrowUp') {
    next = (current - 1 + items.length) % items.length
  } else if (e.key === 'Home') {
    next = 0
  } else if (e.key === 'End') {
    next = items.length - 1
  } else if (e.key === 'Enter' || e.key === ' ') {
    items[current]?.click()
  } else {
    return
  }
  e.preventDefault()
  e.stopPropagation()
  if (next !== null && items.length) {
    items[next]?.focus({ preventScroll: true })
    items[next]?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }
}

const show = (clientX, clientY) => {
  axis.x = clientX
  axis.y = clientY

  nextTick(() => {
    const el = content.value
    if (!el) return
    const rect = el.getBoundingClientRect()
    axis.x = Math.max(8, Math.min(clientX, window.innerWidth - rect.width - 8))
    axis.y = Math.max(8, Math.min(clientY, window.innerHeight - rect.height - 8))
    el.querySelector('.menu-item:not(:disabled)')?.focus({ preventScroll: true })
  })
}

const onMenuClick = (name) => {
  dismiss(true)
  emit('click', name)
}

const removeListeners = () => {
  document.removeEventListener('mousedown', close)
  document.removeEventListener('keydown', onKeydown, true)
  window.removeEventListener('blur', dismiss)
  window.removeEventListener('resize', dismiss)
}

watch(() => model.value, (val) => {
  removeListeners()
  if (!val) return
  // Save the terminal input, not a menu item when repositioning an open menu.
  if (!content.value?.contains(document.activeElement)) returnFocus = document.activeElement
  document.addEventListener('mousedown', close)
  document.addEventListener('keydown', onKeydown, true)
  window.addEventListener('blur', dismiss)
  window.addEventListener('resize', dismiss)
  show(val.x, val.y)
})

onBeforeUnmount(removeListeners)
</script>

<style scoped>
  .terminal-context-menu {
    position: fixed;
    /* Stay below Element Plus dialogs (default z-index starts at 2000). */
    z-index: 1900;
    box-sizing: border-box;
    width: max-content;
    min-width: min(220px, calc(100vw - 16px));
    max-width: calc(100vw - 16px);
    max-height: calc(100vh - 16px);
    max-height: calc(100dvh - 16px);
    overflow: auto;
    overscroll-behavior: contain;
    padding: 6px;
    border: 1px solid #303749;
    border-radius: 10px;
    background: #171a26;
    color: #cbd5e1;
    box-shadow: 0 12px 36px rgba(0, 0, 0, 0.4);
    font-size: 13px;
    color-scheme: dark;
    scrollbar-width: thin;
  }

  .menu-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 24px;
    width: 100%;
    padding: 7px 10px;
    border: 0;
    border-radius: 5px;
    background: transparent;
    color: inherit;
    font: inherit;
    line-height: 1.4;
    text-align: left;
    cursor: pointer;
  }

  .menu-item:not(:disabled):hover,
  .menu-item:focus-visible {
    background: rgba(96, 165, 250, 0.12);
    color: #f1f5f9;
  }

  .menu-item:focus-visible {
    outline: 1px solid #60a5fa;
    outline-offset: -1px;
  }

  .menu-item:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .menu-caption {
    flex: 1 1 auto;
    overflow-wrap: anywhere;
  }

  .menu-shortcut {
    flex: 0 1 auto;
    color: #94a3b8;
    font-size: 11px;
    text-align: right;
  }

  .menu-item.is-danger {
    color: #f87171;
  }

  .menu-item.is-danger:not(:disabled):hover,
  .menu-item.is-danger:focus-visible {
    background: rgba(248, 113, 113, 0.12);
  }

  .menu-separator {
    height: 0;
    margin: 5px 4px;
    border: 0;
    border-top: 1px solid #2a3040;
  }
</style>
