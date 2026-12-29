import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import GroupRateMultipliersModal from '@/components/admin/group/GroupRateMultipliersModal.vue'
import UserAllowedGroupsModal from '@/components/admin/user/UserAllowedGroupsModal.vue'
import type { LocaleCode } from '@/i18n/runtime'
import type { AdminGroup, AdminUser } from '@/types'

const mocks = vi.hoisted(() => ({
  route: { path: '' },
  update: vi.fn(),
  batchSetGroupRateMultipliers: vi.fn(),
  showError: vi.fn()
}))
vi.mock('@/router', () => ({ default: { currentRoute: { value: mocks.route } } }))
vi.mock('@/router/documentTitle', () => ({ applyDocumentTitle: vi.fn() }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: mocks.showError }) }))
vi.mock('@/api/admin', () => ({
  adminAPI: {
    groups: {
      list: async () => ({ items: [group] }),
      getGroupRateMultipliers: async () => [{ user_id: 1, rate_multiplier: 0.3333 }],
      batchSetGroupRateMultipliers: mocks.batchSetGroupRateMultipliers
    },
    users: { update: mocks.update }
  }
}))

const group = {
  id: 7, name: 'Test', platform: 'deepseek', status: 'active', subscription_type: 'standard',
  is_exclusive: false, rate_multiplier: 2
} as AdminGroup
const user = { id: 1, email: 'fixture', allowed_groups: [], group_rates: { 7: 0.5 } } as AdminUser
const limits = {
  zh: '倍率范围为 0.0001 至 999999.9999，最多 4 位小数。',
  en: 'Use a rate from 0.0001 to 999999.9999 with up to four decimal places.'
}

enableAutoUnmount(afterEach)
afterEach(() => vi.clearAllMocks())

async function enter(locale: LocaleCode, path: string, visitGroupsFirst = false) {
  // Each direct entry needs a fresh dictionary and a fresh set of installed scopes.
  vi.resetModules()
  localStorage.setItem('sub2api_locale', locale)
  const { i18n, setLocale } = await import('@/i18n')
  const { ensureRouteLocale } = await import('@/i18n/scopes')
  if (visitGroupsFirst) await ensureRouteLocale('/admin/groups')
  mocks.route.path = path
  await ensureRouteLocale(path)
  const global = {
    plugins: [i18n],
    stubs: {
      BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
      PlatformIcon: true, Icon: true, Pagination: true
    }
  }
  return { global, i18n, setLocale }
}

describe.each(['zh', 'en'] as const)('group rate messages (%s)', locale => {
  const languages = [locale, locale === 'zh' ? 'en' : 'zh'] as const

  it.each([false, true])('validates /admin/users before and after switching languages (groups visited: %s)', async visited => {
    const { global, i18n, setLocale } = await enter(locale, '/admin/users', visited)
    const wrapper = mount(UserAllowedGroupsModal, { props: { show: false, user }, global })
    await wrapper.setProps({ show: true })
    await flushPromises()
    for (const lang of languages) {
      if (lang !== locale) await setLocale(lang)
      expect(i18n.global.te('admin.groups.title', lang)).toBe(visited && lang === locale)
      const hint = wrapper.get('.input-hint').text()
      expect(hint).toContain(limits[lang])
      await wrapper.get('input[type=number]').setValue('0.00001')
      await wrapper.get('button.btn-primary').trigger('click')
      expect(mocks.showError).toHaveBeenLastCalledWith(hint)
      expect(mocks.update).not.toHaveBeenCalled()
    }
  })

  it('validates a batch adjustment on direct /admin/groups entry and after switching languages', async () => {
    const { global, i18n, setLocale } = await enter(locale, '/admin/groups')
    const wrapper = mount(GroupRateMultipliersModal, { props: { show: false, group }, global })
    await wrapper.setProps({ show: true })
    await flushPromises()
    for (const lang of languages) {
      if (lang !== locale) await setLocale(lang)
      expect(i18n.global.te('admin.users.title', lang)).toBe(false)
      const hint = wrapper.get('.input-hint').text()
      expect(hint).toContain(limits[lang])
      // The factor is valid, but 0.3333 × 0.5 would require a fifth decimal place.
      await wrapper.get('input[placeholder="0.5"]').setValue('0.5')
      await wrapper.get('input[placeholder="0.5"] + button').trigger('click')
      expect(mocks.showError).toHaveBeenLastCalledWith(hint)
      expect(wrapper.get<HTMLInputElement>('tbody input[type=number]').element.valueAsNumber).toBe(0.3333)
      expect(mocks.batchSetGroupRateMultipliers).not.toHaveBeenCalled()
    }
  })
})
