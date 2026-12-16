import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { routeLocationKey, START_LOCATION } from 'vue-router'
import EmptyState from '@/components/common/EmptyState.vue'
import SourcesAdminLoadError from '@/components/admin/SourcesAdminLoadError.vue'
import AnnouncementsView from '../AnnouncementsView.vue'
import PromoCodesView from '../PromoCodesView.vue'

const { list, showError } = vi.hoisted(() => ({ list: vi.fn(), showError: vi.fn() }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    announcements: { list },
    promo: { list },
    groups: { getAll: vi.fn().mockResolvedValue([]) }
  }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

enableAutoUnmount(afterEach)

const empty = { items: [], page: 1, page_size: 20, total: 0, pages: 0 }
const options = {
  global: {
    provide: { [routeLocationKey]: START_LOCATION },
    stubs: {
      AppLayout: { template: '<main><slot /></main>' },
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
      Icon: true, ConfirmDialog: true, AnnouncementTargetingEditor: true,
      AnnouncementReadStatusDialog: true, AnnouncementPopup: true
    }
  }
}

beforeEach(() => {
  list.mockReset().mockResolvedValue(empty)
  showError.mockClear()
})

describe('admin list toolbar and results', () => {
  it.each([
    { view: AnnouncementsView, label: 'admin.announcements.createAnnouncement', form: '#announcement-form' },
    { view: PromoCodesView, label: 'admin.promo.createCode', form: '#create-promo-form' }
  ])('opens $label from the unfiltered empty state and omits that prompt on a search miss', async ({ view, label, form }) => {
    vi.useFakeTimers()
    try {
      const wrapper = mount(view, options)
      await flushPromises()
      const emptyState = wrapper.getComponent(EmptyState)
      expect(emptyState.get('button').text()).toBe(label)
      const search = wrapper.get('.console-toolbar input')
      await search.setValue('first')
      await search.setValue('second')
      await vi.advanceTimersByTimeAsync(299)
      expect(list).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(1)
      await flushPromises()
      expect(list).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ search: 'second' }), expect.anything())
      expect(wrapper.getComponent(EmptyState).find('button').exists()).toBe(false)
      expect(wrapper.get('.console-toolbar').text()).toContain(label)
      await search.setValue('')
      await vi.advanceTimersByTimeAsync(300)
      await flushPromises()
      await wrapper.getComponent(EmptyState).get('button').trigger('click')
      await flushPromises()
      expect(wrapper.get(form).exists()).toBe(true)
    } finally {
      vi.useRealTimers()
    }
  })

  it('keeps the newest filter result when an older read fails and cancels the last read on unmount', async () => {
    let reject!: (error: Error) => void
    list.mockReturnValueOnce(new Promise((_, fail) => { reject = fail }))
    const wrapper = mount(PromoCodesView, options)
    await flushPromises()
    const oldSignal = list.mock.calls[0][3].signal
    const refresh = wrapper.get('button[aria-label="common.refresh"]')
    expect(refresh.attributes('disabled')).toBeDefined()
    await wrapper.get('.select-trigger').trigger('click')
    const option = document.querySelectorAll<HTMLElement>('[role="option"]')[1]
    option.click()
    await flushPromises()
    expect(oldSignal.aborted).toBe(true)
    expect(list.mock.lastCall?.[2].status).toBe('active')
    expect(refresh.attributes('disabled')).toBeUndefined()
    reject(new Error('obsolete'))
    await flushPromises()
    expect(showError).not.toHaveBeenCalled()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)

    list.mockRejectedValueOnce(new Error('unavailable'))
    await refresh.trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('admin.promo.failedToLoad')
    list.mockReturnValueOnce(new Promise(() => {}))
    await wrapper.getComponent(SourcesAdminLoadError).get('button').trigger('click')
    expect(list.mock.lastCall?.[2].status).toBe('active')
    const pendingSignal = list.mock.lastCall?.[3].signal
    wrapper.unmount()
    expect(pendingSignal.aborted).toBe(true)
  })
})
