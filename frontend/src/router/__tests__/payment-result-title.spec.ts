import { describe, expect, it } from 'vitest'
import en from '@/i18n/locales/en/billing'
import zh from '@/i18n/locales/zh/billing'
import { i18n } from '@/i18n'
import { ensureRouteLocale } from '@/i18n/scopes'
import { routes } from '@/router/records'
import { resolveRouteDocumentTitle } from '@/router/title'

const statusKeys = ['success', 'subscriptionSuccess', 'processing', 'failed'] as const

describe('/payment/result 浏览器标签标题', () => {
  const record = routes.find(route => route.name === 'PaymentResult')!

  it('路由使用中性标题', () => {
    expect(record.path).toBe('/payment/result')
    expect(record.meta?.titleKey).toBe('payment.result.title')
    for (const key of statusKeys) {
      expect(record.meta?.titleKey).not.toBe(`payment.result.${key}`)
    }
  })

  it.each(['en', 'zh'] as const)('直达页面时加载 %s 标题并保留站点名', async locale => {
    const previous = i18n.global.locale.value
    try {
      i18n.global.locale.value = locale
      await ensureRouteLocale(record.path)
      const { result } = { en, zh }[locale].payment
      expect(result.title.trim().length).toBeGreaterThan(0)
      for (const key of statusKeys) {
        expect(result.title).not.toBe(result[key])
      }
      const route = { name: record.name, meta: record.meta!, params: {} }
      expect(resolveRouteDocumentTitle(route, 'Sources')).toBe(`${result.title} - Sources`)
    } finally {
      i18n.global.locale.value = previous
    }
  })
})
