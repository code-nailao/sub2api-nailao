import { describe, it, expect, vi } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'

// t() 回显 key；带参数时附上 JSON，便于断言计数
vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params ? `${key}:${JSON.stringify(params)}` : key,
    }),
  }
})

import UserDashboardStats from '../UserDashboardStats.vue'
import PlatformBreakdown from '@/features/sources/console/dashboard/PlatformBreakdown.vue'
import type { UserDashboardStats as UserStatsType, PlatformDashboardStats } from '@/api/usage'
import type { PlatformQuotaItem } from '@/types'

function makeStats(over: Partial<UserStatsType> = {}): UserStatsType {
  return {
    total_api_keys: 1,
    active_api_keys: 1,
    total_requests: 0,
    total_input_tokens: 0,
    total_output_tokens: 0,
    total_cache_creation_tokens: 0,
    total_cache_read_tokens: 0,
    total_tokens: 0,
    total_cost: 0,
    total_actual_cost: 0,
    today_requests: 0,
    today_input_tokens: 0,
    today_output_tokens: 0,
    today_cache_creation_tokens: 0,
    today_cache_read_tokens: 0,
    today_tokens: 0,
    today_cost: 0,
    today_actual_cost: 0,
    average_duration_ms: 0,
    rpm: 0,
    tpm: 0,
    by_platform: [],
    ...over,
  }
}

function usage(platform: string, cost: number): PlatformDashboardStats {
  return {
    platform,
    total_requests: 1,
    total_tokens: 10,
    total_actual_cost: cost,
    today_requests: 1,
    today_tokens: 10,
    today_actual_cost: cost,
  }
}

function quota(over: Partial<PlatformQuotaItem> & { platform: string }): PlatformQuotaItem {
  return {
    daily_limit_usd: null,
    weekly_limit_usd: null,
    monthly_limit_usd: null,
    daily_usage_usd: 0,
    weekly_usage_usd: 0,
    monthly_usage_usd: 0,
    ...over,
  } as PlatformQuotaItem
}

function mountPlatforms(stats: UserStatsType, platformQuotas: PlatformQuotaItem[] = []) {
  return mount(PlatformBreakdown, {
    props: { stats, platformQuotas, expanded: true, failed: false, loading: false },
    global: { stubs: { Icon: true } },
  })
}

/** 渲染出的平台卡片，按 DOM 顺序返回 data-platform */
function cardPlatforms(w: VueWrapper): string[] {
  return w.findAll('[data-testid="platform-card"]').map((c) => c.attributes('data-platform') ?? '')
}

describe('UserDashboardStats', () => {
  it('两排概览保留原顺序、金额精度和 Token 口径，不混入平台卡片', () => {
    const stats = makeStats({
      today_actual_cost: 0.0123, today_cost: 0.0456,
      total_actual_cost: 0.5678, total_cost: 0.9012,
      today_tokens: 1234, today_cache_creation_tokens: 23, today_cache_read_tokens: 42,
      total_tokens: 1_200_000, rpm: 7, tpm: 2468, average_duration_ms: 1234,
      by_platform: [usage('test', 0.01)],
    })
    const w = mount(UserDashboardStats, { props: { stats, balance: 1.2, isSimple: false } })
    const rows = w.findAll('.grid')
    expect(rows.map(row => row.findAll('.card').length)).toEqual([4, 4])
    const cards = w.findAll('.card')
    expect(cards.map(card => card.get('p').text())).toEqual([
      'dashboard.balance', 'dashboard.apiKeys', 'dashboard.todayRequests', 'dashboard.todayCost',
      'dashboard.todayTokens', 'dashboard.totalTokens', 'dashboard.performance', 'dashboard.avgResponse',
    ])
    expect(cards[0].text()).toContain('$1.20')
    expect(cards[3].text()).toContain('$0.0123 / $0.0456')
    expect(cards[3].text()).toContain('$0.5678 / $0.9012')
    expect(cards[4].text()).toContain('1.2K')
    expect(cards[4].text()).toContain('dashboard.cache: 65')
    expect(cards[5].text()).toContain('1.2M')
    expect(cards[6].text()).toContain('2.5KTPM')
    expect(cards[7].text()).toContain('1.23s')
    expect(cardPlatforms(w)).toEqual([])
  })
})

describe('PlatformBreakdown 按平台拆分', () => {
  it('只有用量的平台才产生卡片；三档全空的限额记录不产生卡片', () => {
    const w = mountPlatforms(
      makeStats({ total_actual_cost: 0.03, today_actual_cost: 0.03, by_platform: [usage('grok', 0.03)] }),
      [
        quota({ platform: 'anthropic' }),
        quota({ platform: 'openai' }),
        quota({ platform: 'gemini' }),
        quota({ platform: 'grok' }),
      ]
    )
    expect(cardPlatforms(w)).toEqual(['grok'])
    expect(w.text()).toContain('dashboard.platformCount:{"count":1}')
    expect(w.html()).not.toContain('dashboard.platformQuota.title')
  })

  it('配置了限额但没有用量的平台也产生卡片，并渲染配额区', () => {
    const w = mountPlatforms(
      makeStats({ total_actual_cost: 0.03, today_actual_cost: 0.03, by_platform: [usage('grok', 0.03)] }),
      [quota({ platform: 'openai', daily_limit_usd: 10, daily_usage_usd: 2.5 }), quota({ platform: 'anthropic' })]
    )
    // 固定顺序：openai 排在 grok 前
    expect(cardPlatforms(w)).toEqual(['openai', 'grok'])
    expect(w.text()).toContain('dashboard.platformQuota.title')
    expect(w.text()).toContain('dashboard.platformCount:{"count":2}')
  })

  it('同一平台既有用量又有限额只产生一张卡片', () => {
    const w = mountPlatforms(
      makeStats({ total_actual_cost: 1, today_actual_cost: 1, by_platform: [usage('openai', 1)] }),
      [quota({ platform: 'openai', daily_limit_usd: 10, daily_usage_usd: 1 })]
    )
    expect(cardPlatforms(w)).toEqual(['openai'])
    expect(w.text()).toContain('dashboard.platformQuota.title')
  })

  it('限额为 0 的平台视为已配置，渲染禁用态', () => {
    const w = mountPlatforms(makeStats(), [quota({ platform: 'gemini', weekly_limit_usd: 0 })])
    expect(cardPlatforms(w)).toEqual(['gemini'])
    expect(w.text()).toContain('dashboard.platformQuota.disabled')
    expect(w.text()).toContain('dashboard.platformCount:{"count":1}')
  })

  it('固定顺序之外的平台也产生卡片，并排在固定顺序之后', () => {
    const w = mountPlatforms(
      makeStats({ total_actual_cost: 0.5, today_actual_cost: 0, by_platform: [usage('kimi', 0.3), usage('anthropic', 0.2)] })
    )
    expect(cardPlatforms(w)).toEqual(['anthropic', 'kimi'])
    expect(w.text()).toContain('Kimi')
  })

  it('TypeSafe 使用 Jev 标签并位于未知平台之前', () => {
    const w = mountPlatforms(
      makeStats({ total_actual_cost: 0.5, today_actual_cost: 0, by_platform: [usage('kimi', 0.3), usage('typesafe', 0.2)] })
    )
    expect(cardPlatforms(w)).toEqual(['typesafe', 'kimi'])
    expect(w.text()).toContain('TypeSafe / Jev')
  })

  it('总值大于各平台之和时追加"其他"卡片，且不计入平台计数', () => {
    const w = mountPlatforms(
      makeStats({ total_actual_cost: 1.0, today_actual_cost: 0, by_platform: [usage('anthropic', 0.4)] })
    )
    expect(cardPlatforms(w)).toEqual(['anthropic', '__other__'])
    expect(w.text()).toContain('dashboard.platformOther')
    expect(w.text()).toContain('dashboard.platformCount:{"count":1}')
  })

  it('展开后无用量也无已配置限额时显示空态', () => {
    const w = mountPlatforms(makeStats(), [quota({ platform: 'test' })])
    expect(w.text()).toContain('dashboard.platformBreakdownEmpty')
    expect(cardPlatforms(w)).toEqual([])
  })

  it('不同配额窗口独立显示进度、禁用与重置时间，进度不超过上限', () => {
    const w = mountPlatforms(makeStats(), [quota({
      platform: 'test', daily_limit_usd: 10, daily_usage_usd: 8,
      daily_window_resets_at: '2025-01-02T12:00:00Z', weekly_limit_usd: 0,
      monthly_limit_usd: 10, monthly_usage_usd: 11,
    })])
    expect(w.text()).toContain('dashboard.platformQuota.resetsAt')
    expect(w.text()).toContain('dashboard.platformQuota.disabled')
    expect(w.get('.bg-amber-500').attributes('style')).toContain('width: 80%')
    expect(w.get('.bg-red-500[style]').attributes('style')).toContain('width: 100%')
  })
})
