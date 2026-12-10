import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { describe, expect, it, vi } from 'vitest'
import OpsGatewayCapacityCard from '../OpsGatewayCapacityCard.vue'
import { apiClient } from '@/api/client'

vi.mock('@/api/client', () => ({ apiClient: { get: vi.fn() } }))

const response = (queue: number, limit: number, last: number) => ({ data: {
  start_time: '2000-01-02T00:00:00Z', end_time: '2000-01-02T00:05:00Z',
  queue_full_count: queue, concurrency_limit_count: limit, last_minute_count: last
} })

function mountCard() {
  return mount(OpsGatewayCapacityCard, {
    props: { refreshToken: 0 },
    global: { plugins: [createI18n({ legacy: false, locale: 'en', missingWarn: false, fallbackWarn: false })] }
  })
}

describe('site-wide capacity rejection totals', () => {
  it('uses the independent short query and distinguishes zero from unavailable data', async () => {
    vi.mocked(apiClient.get).mockResolvedValueOnce(response(0, 0, 0)).mockRejectedValueOnce(new Error('busy'))
    const wrapper = mountCard()
    try {
      await flushPromises()
      expect(apiClient.get).toHaveBeenCalledWith('/admin/ops/ingress-rejections/capacity-summary', {
        signal: expect.any(AbortSignal), timeout: 1500
      })
      expect(wrapper.get('[data-testid="capacity-queue-full"]').text()).toBe('0')
      await wrapper.setProps({ refreshToken: 1 })
      await flushPromises()
      expect(wrapper.get('[data-testid="capacity-queue-full"]').text()).toBe('—')
      expect(wrapper.get('[data-testid="capacity-period"]').text()).toBe('admin.ops.gatewayCapacity.unavailable')
    } finally {
      wrapper.unmount()
    }
  })

  it('refreshes separate reason counts and ignores obsolete responses', async () => {
    let deliverStale!: (value: ReturnType<typeof response>) => void
    vi.mocked(apiClient.get)
      .mockReturnValueOnce(new Promise(resolve => { deliverStale = resolve }))
      .mockResolvedValueOnce(response(83, 25, 30))
    const wrapper = mountCard()
    try {
      await wrapper.setProps({ refreshToken: 1 })
      await flushPromises()
      deliverStale(response(1, 1, 0))
      await flushPromises()
      expect(wrapper.get('[data-testid="capacity-queue-full"]').text()).toBe('83')
      expect(wrapper.get('[data-testid="capacity-concurrency"]').text()).toBe('25')
      expect(wrapper.get('[data-testid="capacity-rejects-per-second"]').text()).toBe('0.5')
    } finally {
      wrapper.unmount()
    }
  })
})
