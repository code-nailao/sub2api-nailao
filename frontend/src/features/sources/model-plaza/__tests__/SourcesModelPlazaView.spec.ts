import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { ModelPlazaGroup } from '@/api/modelPlaza'
import dashboard from '@/i18n/locales/zh/dashboard'
import SourcesModelPlazaView from '../SourcesModelPlazaView.vue'
import { plazaRouter } from './plazaRouter'

const { auth, getModelPlaza, fetchPublicSettings } = vi.hoisted(() => ({
  auth: { isAuthenticated: false, isAdmin: false },
  getModelPlaza: vi.fn(),
  fetchPublicSettings: vi.fn()
}))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    fetchPublicSettings,
    cachedPublicSettings: { site_name: 'Sources', key_recommended_group_ids: [1] }
  })
}))
vi.mock('@/api/modelPlaza', () => ({ getModelPlaza }))
vi.mock('@/components/layout/AppLayout.vue', () => ({
  default: { template: '<main data-test="embedded"><slot /></main>' }
}))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))

function group(id: number): ModelPlazaGroup {
  return {
    id, name: `Group ${id}`, platform: 'openai', description: '', subscription_type: 'standard',
    rate_multiplier: 1, peak_rate_enabled: false, peak_rate_multiplier: 1, peak_start: '', peak_end: '',
    is_exclusive: false, image_rate_independent: false, image_rate_multiplier: 1,
    video_rate_independent: false, video_rate_multiplier: 1, long_context_pricing_enabled: true,
    models: [{ name: `model-${id}`, platform: 'openai', pricing: null, official_pricing: null }]
  }
}

async function mountView(embedded = false) {
  const router = plazaRouter()
  await router.push(embedded ? '/model-plaza?embedded=1' : '/model-plaza')
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: dashboard } })
  const view = mount(SourcesModelPlazaView, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return view
}

enableAutoUnmount(afterEach)
describe('Main model plaza shell', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    auth.isAuthenticated = false
    auth.isAdmin = false
    getModelPlaza.mockResolvedValue({ description: '', groups: [group(1), group(2)] })
  })

  it('keeps anonymous embedded links standalone and preserves the sign-in redirect', async () => {
    const view = await mountView(true)
    expect(view.find('[data-test="embedded"]').exists()).toBe(false)
    expect(view.get('header').text()).toContain('Sources')
    const login = new URL(view.get<HTMLAnchorElement>('header a').element.href)
    expect(login.pathname).toBe('/login')
    expect(login.searchParams.get('redirect')).toBe('/model-plaza')
    expect(view.text()).toContain(dashboard.modelPlaza.anonymousHint)
    expect(view.find('[data-test="reference-price-editor"]').exists()).toBe(false)
  })

  it.each([false, true])('retains the authenticated navigation target for admin=%s', async (isAdmin) => {
    auth.isAuthenticated = true
    auth.isAdmin = isAdmin
    const view = await mountView()
    expect(view.get('header a').attributes('href')).toBe(isAdmin ? '/admin/dashboard' : '/dashboard')
    expect(view.text()).not.toContain(dashboard.modelPlaza.anonymousHint)
  })

  it('filters the embedded response locally without reloading the catalog or settings', async () => {
    auth.isAuthenticated = true
    const view = await mountView(true)
    expect(view.find('[data-test="embedded"]').exists()).toBe(true)
    expect(view.find('h1').exists()).toBe(false)
    expect(view.findAll('tbody tr')).toHaveLength(2)
    await view.get('[data-group-choice="2"]').trigger('click')
    await view.get('input[type="text"]').setValue('model-1')
    expect(view.text()).toContain(dashboard.modelPlaza.noSearchResult)
    await view.get('[data-recommendation-controls] button[aria-pressed="false"]').trigger('click')
    await view.get('[role="switch"]').setValue(false)
    expect(view.get('tbody').text()).toContain('model-1')
    expect(view.text()).not.toContain('model-2')
    expect(getModelPlaza).toHaveBeenCalledOnce()
    expect(fetchPublicSettings).toHaveBeenCalledOnce()
  })

  it('announces failed loading without issuing a second request', async () => {
    getModelPlaza.mockRejectedValueOnce(new Error('unavailable'))
    const view = await mountView()
    expect(view.get('[role="alert"]').text()).toBe(dashboard.modelPlaza.loadFailed)
    expect(view.find('input').exists()).toBe(false)
    expect(getModelPlaza).toHaveBeenCalledOnce()
  })
})
