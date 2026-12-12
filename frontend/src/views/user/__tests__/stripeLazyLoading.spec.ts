import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'

const frontendRoot = resolve(__dirname, '../../../..')
const stripeConsumers = [
  'src/views/user/StripePaymentView.vue',
  'src/views/user/StripePopupView.vue',
  'src/components/payment/StripePaymentInline.vue',
]

function readFrontendFile(path: string): string {
  return readFileSync(resolve(frontendRoot, path), 'utf8')
}

describe('Checkout SDK lazy-loading contract', () => {
  it.each(stripeConsumers)('%s uses the side-effect-free Stripe loader', (path) => {
    const source = readFrontendFile(path)

    expect(source).toContain("await import('@stripe/stripe-js/pure')")
    expect(source).not.toMatch(/await import\(['"]@stripe\/stripe-js['"]\)/)
  })

  it.each([
    ['@stripe/stripe-js', 'vendor-stripe'],
    ['@airwallex/components-sdk', 'vendor-checkout'],
  ])('keeps %s out of the shared vendor chunk', (sdk, chunk) => {
    const viteConfig = readFrontendFile('vite.config.ts')
    const rule = viteConfig.indexOf(`id.includes('/${sdk}/')`)
    const miscFallback = viteConfig.indexOf("return 'vendor-misc'")

    expect(rule).toBeGreaterThan(-1)
    expect(viteConfig.slice(rule, miscFallback)).toContain(`return '${chunk}'`)
    expect(rule).toBeLessThan(miscFallback)
  })
})
