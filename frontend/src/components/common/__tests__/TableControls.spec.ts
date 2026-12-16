import { DOMWrapper, enableAutoUnmount, mount, shallowMount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { realUiControls } from '@/__tests__/uiPrimitives'
import common from '@/i18n/locales/en/common'
import dashboard from '@/i18n/locales/en/dashboard'
import Pagination from '../Pagination.vue'
import DataTable from '../DataTable.vue'
import DateRangePicker from '../DateRangePicker.vue'

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.restoreAllMocks()
  localStorage.removeItem('table-page-size')
  document.body.replaceChildren()
})

function plugins() {
  return [
    createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: {} }] }),
    createI18n({ legacy: false, locale: 'en', messages: { en: { ...common, ...dashboard } } })
  ]
}

describe('list controls', () => {
  it('keeps the real next-page action in a shallow view that opts in to controls', async () => {
    const wrapper = shallowMount(Pagination, {
      props: { page: 1, pageSize: 10, total: 12 },
      global: {
        plugins: plugins(),
        renderStubDefaultSlot: true,
        stubs: { ...realUiControls, Select: false }
      }
    })
    const next = wrapper.get('nav[aria-label="Pagination"] button:last-child')
    expect(next.attributes('aria-label')).toBe('Next')
    await next.trigger('click')
    expect(wrapper.emitted('update:page')).toEqual([[2]])
  })

  it('keeps desktop links and the compact previous and next controls in sync', async () => {
    const wrapper = mount(Pagination, {
      props: { page: 1, pageSize: 10, total: 130, showPageSizeSelector: false },
      global: { plugins: plugins() }
    })
    const pages = wrapper.get('nav[aria-label="Pagination"]')
    const [previous, next] = wrapper.findAll('button')
    expect(previous.element.disabled).toBe(true)
    expect(pages.get('[aria-current="page"]').text()).toBe('1')
    expect(pages.get('[aria-label="Previous"]').attributes('disabled')).toBeDefined()
    await next.trigger('click')
    await pages.get('button:last-child').trigger('click')
    await pages.get('[aria-label="Go to page 13"]').trigger('click')
    expect(wrapper.emitted('update:page')).toEqual([[2], [2], [13]])
    await wrapper.setProps({ page: 13 })
    expect(next.element.disabled).toBe(true)
    expect(pages.get('[aria-current="page"]').text()).toBe('13')
    expect(pages.get('[aria-label="Next"]').attributes('disabled')).toBeDefined()
    await previous.trigger('click')
    await pages.get('[aria-current="page"]').trigger('click')
    expect(wrapper.emitted('update:page')).toEqual([[2], [2], [13], [12]])
  })

  it('selects and persists the page size even for a single page', async () => {
    const wrapper = mount(Pagination, {
      props: { page: 1, pageSize: 10, total: 3 },
      global: { plugins: plugins() }
    })
    const selector = wrapper.get('.page-size-select button')
    expect(selector.text()).toBe('10')
    await selector.trigger('click')
    const options = [...document.querySelectorAll<HTMLElement>('[role="option"]')]
    const option = options.find(item => item.textContent?.trim() === '50')!
    await new DOMWrapper(option).trigger('click')
    expect(wrapper.emitted('update:pageSize')).toEqual([[50]])
    expect(localStorage.getItem('table-page-size')).toBe('50')
    expect(wrapper.emitted('update:page')).toBeUndefined()
  })

  it('preserves sticky columns, scoped actions and keyboard sorting without sorting from a nested control', async () => {
    const wrapper = mount(DataTable, {
      props: {
        serverSideSort: true,
        columns: [
          { key: 'select', label: 'Select' }, { key: 'name', label: 'Name', sortable: true },
          { key: 'actions', label: 'Actions' }
        ],
        data: [{ id: 1, name: 'Item' }]
      },
      slots: {
        'header-name': '<button>Details</button>',
        'cell-actions': '<template #cell-actions="{ row }"><button>Edit {{ row.name }}</button></template>'
      },
      global: { plugins: plugins() }
    })
    for (const section of ['thead', 'tbody']) {
      const row = wrapper.get(section)
      expect(row.get('.sticky-col-left-first')).toBeDefined()
      expect(row.get('.sticky-col-left-second')).toBeDefined()
      expect(row.get('.sticky-col-right')).toBeDefined()
    }
    expect(wrapper.get('tbody .sticky-col-right button').text()).toBe('Edit Item')
    const header = wrapper.get('thead .sticky-col-left-second')
    await header.get('button').trigger('keydown', { key: 'Enter' })
    expect(wrapper.emitted('sort')).toBeUndefined()
    await header.trigger('keydown', { key: 'Enter' })
    await header.trigger('keydown', { key: ' ' })
    expect(wrapper.emitted('sort')).toEqual([['name', 'asc'], ['name', 'desc']])
  })

  it('keeps custom dates inside a resized viewport and only emits on Apply', async () => {
    const wrapper = mount(DateRangePicker, {
      attachTo: document.body,
      props: { startDate: '2026-10-02', endDate: '2026-10-06' },
      global: { plugins: plugins() }
    })
    const width = vi.spyOn(document.documentElement, 'clientWidth', 'get').mockReturnValue(320)
    vi.spyOn(wrapper.element, 'getBoundingClientRect').mockReturnValue(new DOMRect(180, 10, 110, 36))
    await wrapper.get('.date-picker-trigger').trigger('click')
    const dropdown = wrapper.get<HTMLElement>('.date-picker-dropdown').element
    expect([dropdown.style.width, dropdown.style.left]).toEqual(['304px', '-172px'])
    width.mockReturnValue(900)
    window.dispatchEvent(new Event('resize'))
    await nextTick()
    expect([dropdown.style.width, dropdown.style.left]).toEqual(['320px', '0px'])
    const [start, end] = wrapper.findAll('input')
    await start.setValue('2026-10-03')
    expect(end.attributes('min')).toBe('2026-10-03')
    await end.setValue('2026-10-05')
    expect(start.attributes('max')).toBe('2026-10-05')
    expect(wrapper.emitted('change')).toBeUndefined()
    await wrapper.get('.date-picker-apply').trigger('click')
    expect(wrapper.emitted('change')).toEqual([[{ startDate: '2026-10-03', endDate: '2026-10-05', preset: null }]])
  })
})
