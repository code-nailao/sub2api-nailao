import { mount, RouterLinkStub } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { UsageLog } from '@/types'
import UserDashboardRecentUsage from '../UserDashboardRecentUsage.vue'

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

const log = {
  id: 1, model: 'sample', created_at: '2025-02-02T12:00:00Z',
  input_tokens: 5, output_tokens: 2, cache_creation_tokens: 3, cache_read_tokens: 4,
  actual_cost: 0, total_cost: 0,
} as UsageLog

function render(data?: UsageLog[]) {
  return mount(UserDashboardRecentUsage, {
    props: { data, loading: !data, failed: false, startDate: '2025-02-02', endDate: '2025-02-02', isSimple: false },
    global: { stubs: { RouterLink: RouterLinkStub, Icon: true } },
  })
}

describe('UserDashboardRecentUsage', () => {
  it('首载只有一条记录时仍保留加载区的五行高度，不补空行', async () => {
    const view = render()
    const fiveRows = 'min-h-[17.5rem]'
    expect(view.get('[role="status"]').element.parentElement?.classList).toContain(fiveRows)

    await view.setProps({ data: [log], loading: false })
    expect(view.find('[role="status"]').exists()).toBe(false)
    expect(view.get('ul').classes()).toContain(fiveRows)
    expect(view.findAll('li')).toHaveLength(1)
    expect(view.get('li').text()).toContain('14 dashboard.tokens')
  })

  it('同条件刷新保留原记录，失败时仍可查看旧数据', async () => {
    const view = render([log])
    const row = view.get('li').element
    await view.setProps({ loading: true })
    expect(view.attributes('aria-busy')).toBe('true')
    expect(view.find('[role="status"]').exists()).toBe(false)
    expect(view.get('li').element).toBe(row)

    await view.setProps({ loading: false, failed: true })
    expect(view.get('[role="alert"]').text()).toContain('dashboard.showingPrevious')
    expect(view.get('li').element).toBe(row)
  })
})
