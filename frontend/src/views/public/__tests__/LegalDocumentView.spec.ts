import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/common'
import landing from '@/i18n/locales/en/landing'
import LegalDocumentView from '../LegalDocumentView.vue'

const settings = {
  site_name: 'Sources',
  login_agreement_documents: [
    { id: 'terms', title: 'Terms', content_md: '## Introduction\n\n[Details](#details)' },
    { id: 'empty', title: 'Empty', content_md: '' }
  ]
}
const fetchPublicSettings = vi.fn()
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ cachedPublicSettings: settings, fetchPublicSettings })
}))

enableAutoUnmount(afterEach)

async function render(id: string) {
  const placeholder = { template: '<div />' }
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/legal/:documentId', component: LegalDocumentView },
      { path: '/home', component: placeholder },
      { path: '/login', component: placeholder }
    ]
  })
  await router.push('/legal/' + id)
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { en: { ...en, ...landing } } })
  const wrapper = mount(LegalDocumentView, { global: { plugins: [router, i18n] } })
  await flushPromises()
  return { router, wrapper }
}

describe('LegalDocumentView', () => {
  beforeEach(() => fetchPublicSettings.mockReset().mockResolvedValue(settings))

  it('renders the configured identity, legal markdown and the original navigation', async () => {
    const { wrapper, router } = await render('terms')
    expect(wrapper.get('header a[href="/home"]').text()).toBe('Sources')
    expect(wrapper.get('article h1').text()).toBe('Terms')
    expect(wrapper.get('article h2').text()).toBe('Introduction')
    expect(wrapper.get('article a').attributes('href')).toBe('#details')
    await wrapper.get('header a[href="/login"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/login')
  })

  it('distinguishes an empty document from a missing one after route changes', async () => {
    const { wrapper, router } = await render('empty')
    expect(wrapper.get('article').text()).toContain(en.legal.empty)
    await router.push('/legal/missing')
    expect(wrapper.get('h1').text()).toBe(en.legal.notFound)
    expect(wrapper.find('article').exists()).toBe(false)
  })

  it('announces a settings load failure', async () => {
    fetchPublicSettings.mockResolvedValueOnce(null)
    const { wrapper } = await render('terms')
    expect(wrapper.get('[role="alert"]').text()).toContain(en.legal.loadFailed)
    expect(wrapper.find('article').exists()).toBe(false)
  })
})
