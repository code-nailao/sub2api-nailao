import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/admin/accounts'
import zh from '@/i18n/locales/zh/admin/accounts'
import AccountBulkActionsBar from '../AccountBulkActionsBar.vue'

const barWidth = vi.hoisted(() => ({ value: 0 }))
vi.mock('@vueuse/core', async importOriginal => ({
  ...await importOriginal<typeof import('@vueuse/core')>(),
  useElementSize: () => ({ width: barWidth })
}))

let wrapper: VueWrapper

async function mountBar(width: number, locale = 'zh', selectedIds: number[] = []) {
  barWidth.value = width
  wrapper = mount(AccountBulkActionsBar, {
    attachTo: document.body,
    props: { selectedIds, probeEligible: true, totalResults: 12, selectingAll: false, allResultsSelected: false },
    global: {
      plugins: [createI18n({ legacy: false, locale, messages: { zh: { admin: zh }, en: { admin: en } } })]
    }
  })
  await nextTick()
}

function button(label: string) {
  const match = Array.from(document.querySelectorAll('button')).find(item =>
    (item.getAttribute('aria-label') || item.textContent?.trim()) === label
  )
  if (!match) throw new Error(`Missing button: ${label}`)
  return match
}

const menu = () => document.querySelector('[role="menu"]')

afterEach(() => {
  wrapper.unmount()
})

describe('AccountBulkActionsBar', () => {
  it('keeps select-all and filtered update available without a selection', async () => {
    await mountBar(288)
    expect(wrapper.findAll('button')).toHaveLength(2)
    button('全选所有结果（12）').click()
    button('按筛选更新').click()
    expect(wrapper.emitted('select-all-results')).toEqual([[]])
    expect(wrapper.emitted('edit-filtered')).toEqual([[]])
    expect(wrapper.emitted('edit-selected')).toBeUndefined()

    await wrapper.setProps({ selectingAll: true })
    expect(button('正在选择全部结果...').disabled).toBe(true)
    await wrapper.setProps({ selectingAll: false, totalResults: 0 })
    expect(wrapper.findAll('button')).toHaveLength(1)
    expect(button('按筛选更新').disabled).toBe(false)
  })

  it('keeps one row and distinct scopes through selection, select-all and clear', async () => {
    await mountBar(1044, 'en')
    const row = wrapper.element
    expect(wrapper.classes()).toEqual(expect.arrayContaining(['shrink-0', 'whitespace-nowrap', 'overflow-x-auto']))
    expect(wrapper.text()).toContain('Bulk Edit Accounts')
    await wrapper.setProps({ selectedIds: [1] })
    expect(wrapper.find('.flex-wrap').exists()).toBe(false)
    button('Select this page').click()
    button('Select all results (12)').click()
    button('Update selected').click()
    expect(wrapper.emitted('select-page')).toEqual([[]])
    expect(wrapper.emitted('select-all-results')).toEqual([[]])
    expect(wrapper.emitted('edit-selected')).toEqual([[]])
    expect(wrapper.emitted('edit-filtered')).toBeUndefined()
    button('Update by filter').click()
    expect(wrapper.emitted('edit-filtered')).toEqual([[]])

    await wrapper.setProps({ selectedIds: [1, 2], totalResults: 2, allResultsSelected: true })
    expect(wrapper.get('[role="status"]').text()).toBe('All 2 account(s) selected')
    expect(wrapper.text()).not.toContain('Select all results')
    button('Clear selection').click()
    expect(wrapper.emitted('clear')).toEqual([[]])
    await wrapper.setProps({ selectedIds: [], allResultsSelected: false })
    expect(wrapper.element).toBe(row)
    expect(wrapper.find('[aria-haspopup]').exists()).toBe(false)
  })

  it.each([[288, 'en', 'Bulk probe settings'], [358, 'zh', '批量设置探针'], [1044, 'zh', '批量设置探针']] as const)(
    'keeps probe settings on the bar at %i px and disabled during select-all', async (width, locale, label) => {
      await mountBar(width, locale, [1])
      expect(wrapper.text()).toContain(label)
      button(label).click()
      expect(wrapper.emitted('probe-plans')).toEqual([[]])
      await wrapper.setProps({ selectingAll: true })
      expect(button(label).disabled).toBe(true)
      button(label).click()
      expect(wrapper.emitted('probe-plans')).toHaveLength(1)
      await wrapper.get('[aria-haspopup="menu"]').trigger('click')
      expect(menu()?.textContent).not.toContain(label)
      await wrapper.setProps({ selectedIds: [] })
      expect(wrapper.text()).not.toContain(label)
    }
  )

  it('removes the probe action without removing other batch controls for mixed platforms', async () => {
    await mountBar(1044, 'zh', [1, 2])
    await wrapper.setProps({ probeEligible: false })
    expect(wrapper.text()).not.toContain('批量设置探针')
    expect(wrapper.text()).toContain('更新所选')
    await wrapper.setProps({ selectedIds: [1], probeEligible: true })
    expect(wrapper.text()).toContain('批量设置探针')
  })

  it('keeps every secondary action reachable in the narrow menu with its original payload', async () => {
    await mountBar(358, 'zh', [1])
    expect(wrapper.findAll('button')).toHaveLength(4)
    button('更新所选').click()
    expect(wrapper.emitted('edit-selected')).toEqual([[]])
    expect(wrapper.emitted('edit-filtered')).toBeUndefined()
    const actions = [
      ['本页全选', 'select-page'],
      ['全选所有结果（12）', 'select-all-results'],
      ['批量重置状态', 'reset-status'],
      ['批量刷新令牌', 'refresh-token'],
      ['探测上游倍率', 'probe-upstream-billing'],
      ['批量启用调度', 'toggle-schedulable', true],
      ['批量停止调度', 'toggle-schedulable', false],
      ['批量删除', 'delete'],
      ['按筛选更新', 'edit-filtered']
    ] as const
    for (const [label, event, ...args] of actions) {
      button('更多操作').click()
      await nextTick()
      expect(menu()?.parentElement).toBe(document.body)
      button(label).click()
      await nextTick()
      expect(wrapper.emitted(event)?.at(-1)).toEqual(args)
      expect(menu()).toBeNull()
    }
  })

  it('moves focus past disabled actions, returns it on Escape and closes when selection disappears', async () => {
    await mountBar(288, 'en', [1])
    await wrapper.setProps({ selectingAll: true })
    const trigger = wrapper.get('[aria-haspopup="menu"]')
    await trigger.trigger('keydown', { key: 'ArrowDown' })
    expect(trigger.attributes('aria-expanded')).toBe('true')
    expect(document.activeElement).toBe(button('Select this page'))
    expect(button('Selecting all results...').disabled).toBe(true)
    document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }))
    expect(document.activeElement).toBe(button('Reset Status'))
    document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await nextTick()
    expect(menu()).toBeNull()
    expect(document.activeElement).toBe(trigger.element)
    expect(trigger.attributes('aria-expanded')).toBe('false')
    await trigger.trigger('keydown', { key: 'ArrowUp' })
    expect(document.activeElement).toBe(button('Update by filter'))
    await wrapper.setProps({ selectedIds: [] })
    expect(menu()).toBeNull()
    await wrapper.setProps({ selectedIds: [1, 2], allResultsSelected: true, selectingAll: false })
    expect(wrapper.get('[role="status"]').text()).toBe('All 2 selected')
    expect(menu()).toBeNull()
  })
})
