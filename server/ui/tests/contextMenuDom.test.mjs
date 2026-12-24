import test, { after } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { Window } from 'happy-dom'
import { parse, compileScript } from '@vue/compiler-sfc'

const window = new Window()
for (const name of ['window', 'document', 'HTMLElement', 'Element', 'SVGElement', 'Node', 'Event', 'MouseEvent', 'KeyboardEvent']) {
  globalThis[name] = name === 'window' ? window : window[name]
}
const { createApp, h, ref, nextTick } = await import('vue')
const source = readFileSync(new URL('../src/components/ContextMenu.vue', import.meta.url), 'utf8')
const { descriptor } = parse(source)
const script = compileScript(descriptor, { id: 'menu-dom-test', inlineTemplate: true })
const code = script.content.replace(/from ["']vue["']/g, `from '${import.meta.resolve('vue')}'`)
const { default: ContextMenu } = await import(`data:text/javascript;base64,${Buffer.from(code).toString('base64')}`)
after(() => window.happyDOM.abort())

async function setup(menus = [{ name: 'copy' }, { name: 'paste' }]) {
  const host = document.createElement('div')
  const trigger = document.createElement('textarea')
  document.body.append(trigger, host)
  trigger.focus()
  const model = ref(null)
  const clicked = []
  const app = createApp({
    render: () => h(ContextMenu, {
      modelValue: model.value,
      'onUpdate:modelValue': value => { model.value = value },
      menus,
      onClick: name => clicked.push(name)
    })
  })
  app.mount(host)
  model.value = { x: 10, y: 20 }
  await nextTick()
  await nextTick()
  return {
    model, clicked, trigger,
    buttons: () => [...document.querySelectorAll('.menu-item')],
    async stop() { app.unmount(); host.remove(); trigger.remove(); await nextTick() }
  }
}

function key(name) {
  document.activeElement.dispatchEvent(new window.KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true }))
}

// Use identity assertions without printing entire DOM trees on failure.
function focused(element, message) {
  assert.ok(document.activeElement === element, message)
}

test('menu supports arrow navigation, activation and focus restoration', async() => {
  const h = await setup()
  try {
    focused(h.buttons()[0], 'first menu item should have focus')
    const scrolls = []
    h.buttons().forEach(button => {
      button.scrollIntoView = options => scrolls.push({ button, options })
    })
    key('ArrowUp')
    focused(h.buttons()[1], 'ArrowUp should wrap to last item')
    assert.equal(scrolls.length, 1, 'navigation must reveal an off-screen menu item')
    assert.ok(scrolls[0].button === h.buttons()[1])
    assert.deepEqual(scrolls[0].options, { block: 'nearest', inline: 'nearest' })
    key('Home')
    focused(h.buttons()[0], 'Home should focus first item')
    key('End')
    focused(h.buttons()[1], 'End should focus last item')
    key('Enter')
    await nextTick()
    assert.deepEqual(h.clicked, ['paste'])
    assert.equal(h.model.value, null)
    focused(h.trigger, 'activation should restore terminal input focus')
  } finally {
    await h.stop()
  }
})

test('disabled actions cannot be clicked and are skipped by keyboard navigation', async() => {
  const h = await setup([{ name: 'upload', disabled: true }, { name: 'copy' }, { name: 'download', disabled: true }])
  try {
    assert.equal(h.buttons()[0].disabled, true)
    focused(h.buttons()[1], 'the first enabled action should have focus')
    h.buttons()[0].click()
    assert.deepEqual(h.clicked, [])
    key('ArrowDown')
    focused(h.buttons()[1], 'navigation should skip disabled actions')
    key('Enter')
    await nextTick()
    assert.deepEqual(h.clicked, ['copy'])
  } finally {
    await h.stop()
  }
})

test('Escape dismisses the menu and restores the terminal input focus', async() => {
  const h = await setup()
  try {
    key('Escape')
    await nextTick()
    assert.equal(h.model.value, null)
    focused(h.trigger, 'Escape should restore terminal input focus')
  } finally {
    await h.stop()
  }
})

test('outside clicks close without stealing focus from their destination', async() => {
  const h = await setup()
  const outside = document.createElement('input')
  document.body.append(outside)
  try {
    outside.dispatchEvent(new window.MouseEvent('mousedown', { bubbles: true }))
    outside.focus()
    await nextTick()
    assert.equal(h.model.value, null)
    focused(outside, 'outside click must not steal focus')
  } finally {
    outside.remove()
    await h.stop()
  }
})

test('window blur closes the menu without restoring focus into the page', async() => {
  const h = await setup()
  let focusCalls = 0
  h.trigger.focus = () => { focusCalls++ }
  try {
    window.dispatchEvent(new window.Event('blur'))
    await nextTick()
    assert.equal(h.model.value, null)
    assert.equal(focusCalls, 0)
  } finally {
    await h.stop()
  }
})

test('programmatic dismissal leaves dialog focus alone', async() => {
  const h = await setup()
  const input = document.createElement('input')
  document.body.append(input)
  try {
    h.model.value = null
    input.focus()
    await nextTick()
    assert.equal(document.querySelector('.terminal-context-menu'), null)
    focused(input, 'a dialog must retain its input focus')
  } finally {
    input.remove()
    await h.stop()
  }
})

test('edge positioning clamps to the viewport and reopening preserves the return target', async() => {
  const h = await setup()
  const oldWidth = window.innerWidth
  const oldHeight = window.innerHeight
  try {
    window.innerWidth = 390
    window.innerHeight = 480
    const menu = document.querySelector('.terminal-context-menu')
    // DOM emulation has no layout engine; supply measured dimensions explicitly.
    menu.getBoundingClientRect = () => ({ width: 250, height: 460 })
    h.model.value = { x: 389, y: 479 }
    await nextTick()
    await nextTick()
    await nextTick() // Render the position measured in the component's nextTick.
    assert.equal(menu.style.left, '132px')
    assert.equal(menu.style.top, '12px')
    key('Escape')
    await nextTick()
    focused(h.trigger, 'repositioning must not replace the terminal return target')
  } finally {
    window.innerWidth = oldWidth
    window.innerHeight = oldHeight
    await h.stop()
  }
})
