import { afterEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { usePendingAdminPage } from './usePendingAdminPage'

enableAutoUnmount(afterEach)

function render() {
  const page = ref<string | undefined>('admin-usage')
  const dialog = ref(true)
  const read = vi.fn()
  const content = defineComponent({
    setup() {
      read()
      return () => h('input')
    },
  })
  const view = mount(defineComponent({
    setup() {
      const pending = usePendingAdminPage(() => page.value, () => dialog.value)
      return () => h('main', [pending.value ? null : h(content, { key: page.value }), dialog.value ? h('dialog') : null])
    },
  }))
  return { view, page, dialog, read }
}

describe('admin route presentation behind the mandatory dialog', () => {
  it('waits to mount the destination until the dialog is no longer required', async () => {
    const { view, page, dialog, read } = render()
    expect(view.get('dialog')).toBeTruthy()
    expect(read).not.toHaveBeenCalled()
    page.value = 'admin-settings'
    await nextTick()
    expect(read).not.toHaveBeenCalled()
    dialog.value = false
    await nextTick()
    expect(read).toHaveBeenCalledTimes(1)
    const field = view.get('input')
    await field.setValue('draft')
    dialog.value = true
    await nextTick()
    expect(view.get('dialog')).toBeTruthy()
    expect(view.get('input').element.value).toBe('draft')
    page.value = 'admin-usage'
    await nextTick()
    expect(view.find('input').exists()).toBe(false)
    expect(read).toHaveBeenCalledTimes(1)
  })

  it('leaves the public and personal routes to their own guards', async () => {
    const { view, page, read } = render()
    page.value = undefined
    await nextTick()
    expect(view.get('dialog')).toBeTruthy()
    expect(read).toHaveBeenCalledTimes(1)
  })
})
