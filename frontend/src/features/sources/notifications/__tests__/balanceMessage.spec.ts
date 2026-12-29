import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import { it, expect, vi } from 'vitest'
import MessageCenter from '../MessageCenter.vue'

const read = vi.hoisted(() => vi.fn())
const item = vi.hoisted(() => ({
  id: 'balance_eta:1:5', target_id: 1, tier: 5, kind: 'balance_eta', unread: true, created_at: new Date().toISOString()
}))
vi.mock('@/api/notifications', () => ({
  notificationsAPI: () => ({ read, unread: async () => 1, list: async () => ({ items: [item], total: 1, unread: 1 }) })
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }) }))
vi.mock('@/stores/announcements', () => ({
  useAnnouncementStore: () => ({ unreadCount: 0, announcements: [], loading: false, fetchAnnouncements: vi.fn() })
}))
vi.mock('@/api/invoices', () => ({ invoicesAPI: {} }))
vi.mock('../../invoices/InvoiceDownload.vue', () => ({ default: { template: '<div/>' } }))
vi.mock('@/utils/format', () => ({ formatRelativeTime: () => '', formatRelativeWithDateTime: () => '' }))

it.each(['balance_eta', 'balance_low', 'balance_exhausted', 'wallet_eta'])('visits %s and records exactly one read receipt', async (kind) => {
  item.kind = kind
  item.unread = true
  read.mockReset()
  const router = createRouter({
    history: createMemoryHistory(),
    routes: ['/', '/profile', '/admin/upstream-balances'].map(path => ({ path, component: { template: '<div/>' } }))
  })
  await router.push(kind === 'balance_low' ? '/profile?tab=notifications' : '/')
  await router.isReady()
  const wrapper = mount(MessageCenter, {
    props: { scope: kind === 'wallet_eta' ? 'admin' : 'user' },
    global: {
      plugins: [router, createI18n({ legacy: false, locale: 'zh', missingWarn: false, fallbackWarn: false })],
      stubs: { BaseDialog: { props: ['show'], template: '<div v-if="show"><slot/></div>' }, Icon: true }
    }
  })
  await flushPromises()
  await wrapper.get('button').trigger('click')
  await flushPromises()
  await wrapper.findAll('[role=tab]')[1].trigger('click')
  await flushPromises()
  await wrapper.get('.message-open').trigger('click')
  await flushPromises()
  expect(wrapper.get('button').attributes('aria-expanded')).toBe('false')
  expect(read).toHaveBeenCalledTimes(1)
  expect(router.currentRoute.value.fullPath).toBe(kind === 'wallet_eta' ? '/admin/upstream-balances' : '/profile?tab=notifications')
  wrapper.unmount()
})
