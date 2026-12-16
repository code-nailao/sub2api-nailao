import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import NotFoundView from '../NotFoundView.vue'

enableAutoUnmount(afterEach)

describe('NotFoundView', () => {
  it('localizes the page and preserves history and dashboard navigation', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: ['/previous', '/missing', '/dashboard'].map(path => ({ path, component: NotFoundView }))
    })
    await router.push('/previous')
    await router.push('/missing')
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
    const wrapper = mount(NotFoundView, { global: { plugins: [router, i18n] } })
    expect(wrapper.get('h1').text()).toContain(zh.errors.pageNotFound)
    expect(wrapper.get('button').text()).toBe(zh.common.back)
    expect(wrapper.text()).toContain('需要帮助')
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(wrapper.text()).toContain('Need help?')
    expect(wrapper.get('a[href="/dashboard"]').text()).toBe(en.home.goToDashboard)
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/previous')
    await wrapper.get('a[href="/dashboard"]').trigger('click')
    await flushPromises()
    expect(router.currentRoute.value.path).toBe('/dashboard')
  })
})
