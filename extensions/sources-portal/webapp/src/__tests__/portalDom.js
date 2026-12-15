// Mount real Portal components with the standalone Nuxt UI provider. CSS is checked in Chrome.
import { afterEach, beforeEach, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import UApp from '@nuxt/ui/components/App.vue'

let app
beforeEach(() => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({
    matches: false, addEventListener() {}, removeEventListener() {}
  })))
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    disconnect() {}
  })
  document.body.innerHTML = '<div id="app"></div>'
})
afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

export async function flush() {
  await new Promise(resolve => setTimeout(resolve, 0))
  await nextTick()
}

export async function render(content) {
  app = createApp({ render: () => h(UApp, { toaster: null }, content) })
  app.mount('#app')
  await flush()
}

export function get(selector, root = document) {
  const el = root.querySelector(selector)
  if (!el) throw Error('Missing element ' + selector)
  return el
}

export function all(selector, root = document) {
  return Array.from(root.querySelectorAll(selector))
}

export function button(label, root) {
  const el = all('button', root).find(node => node.textContent.trim() === label)
  if (!el) throw Error('Missing button ' + label)
  return el
}

export async function click(label, root) {
  button(label, root).click()
  await flush()
}

export async function input(selector, value) {
  const el = typeof selector === 'string' ? get(selector) : selector
  el.value = value
  el.dispatchEvent(new Event(el.matches('select') ? 'change' : 'input', { bubbles: true }))
  await nextTick()
}
