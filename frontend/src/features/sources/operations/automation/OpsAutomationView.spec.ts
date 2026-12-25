import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { nextTick } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AutomationScopeSelect from './AutomationScopeSelect.vue'
import OpsAutomationView from './OpsAutomationView.vue'
import type { AutomationConfig, AutomationPreview } from './api'

const client = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: client }))

const config: AutomationConfig = {
  revision: 0, changed_at: '', timer_enabled: false, templates: [],
  promotion: { enabled: false, group_ids: [], successes: 20, step: 1, maximum: 10, cooldown_minutes: 5 },
  ranking: { enabled: false, fallback_enabled: false, group_ids: [], window_minutes: 60, minimum_samples: 10, effect_weight: 75, rate_weight: 25, minimum_quota_percent: 10, maximum_load_percent: 90 },
  admission: { enabled: false, model: '', bank_ids: [], group_ids: [], maximum_age_minutes: 60 },
}
const account = { id: 7, name: 'Synthetic account', auth_type: 'oauth', schedulable: true }
const ready: AutomationPreview = {
  account_id: 7, policy_revision: 1, schedulable: true, group_ids: [2], group_risks: [], time_zone: 'UTC',
  execute_at: '2040-01-03T15:00:00Z', restore_at: '2040-01-03T16:00:00Z', can_save: true, reason: '',
  issued_at: '2040-01-03T14:45:00Z', confirmation: 'synthetic-confirmation',
}
const result = <T>(items: T[], page = 1, pages = 1) => ({ data: { items, page, pages, total: pages * items.length, page_size: 10 } })

let wrapper: VueWrapper | undefined
function open(locale = 'en') {
  wrapper = mount(OpsAutomationView, {
    global: {
      plugins: [createI18n({ legacy: false, locale })],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        TotpStepUpDialog: { props: ['controller'], template: '<button v-if="controller.visible.value" @click="controller.onVerified()">Verify test session</button>' },
        Pagination: { props: ['page'], emits: ['update:page'], template: '<button @click="$emit(\'update:page\', page+1)">Next test page</button>' },
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
        RouterLink: { template: '<a><slot /></a>' },
      },
    },
  })
  return wrapper
}
function button(view: VueWrapper, name: string) {
  const match = view.findAll('button').find(item => item.text() === name)
  if (!match) throw new Error(`Missing button ${name}`)
  return match
}

beforeEach(() => {
  vi.resetAllMocks()
  client.get.mockImplementation(async (url: string, { params } = {}) => {
    if (url.endsWith('/config')) return { data: config }
    if (url.endsWith('/options')) return { data: { groups: [{ id: 2, name: 'Fixture group' }], banks: [] } }
    if (url.endsWith('/accounts')) return result(params?.page === 2 ? [] : [account], params?.page ?? 1, 2)
    return result([])
  })
})
afterEach(() => wrapper?.unmount())

describe('Account automation view', () => {
  it('waits for options and keeps saved IDs disabled on failure until retry succeeds', async () => {
    const saved = { ...config, promotion: { ...config.promotion, group_ids: [2, 99] } }
    let failOptions!: () => void
    client.get.mockResolvedValueOnce({ data: saved })
      .mockReturnValueOnce(new Promise((_, reject) => { failOptions = () => reject(new Error()) }))
    const view = open()
    await flushPromises()
    expect(view.get('[role=status]').text()).toContain('Loading')
    expect(view.find('form').exists()).toBe(false)
    expect(view.findAllComponents(AutomationScopeSelect)).toHaveLength(0)
    failOptions()
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('Retry')
    const pickers = view.findAllComponents(AutomationScopeSelect)
    expect(pickers).toHaveLength(4)
    expect(pickers.every(picker => picker.props('disabled'))).toBe(true)
    expect(pickers[0].props('modelValue')).toEqual([2, 99])
    let finishOptions!: () => void
    client.get.mockResolvedValueOnce({ data: saved })
      .mockReturnValueOnce(new Promise(resolve => {
        finishOptions = () => resolve({ data: { groups: [{ id: 2, name: 'Fixture group' }], banks: [] } })
      }))
    await button(view, 'Retry').trigger('click')
    await flushPromises()
    expect(view.find('form').exists()).toBe(false)
    finishOptions()
    await flushPromises()
    expect(view.find('[role=status]').exists()).toBe(false)
    expect(view.find('[role=alert]').exists()).toBe(false)
    const promotion = view.getComponent(AutomationScopeSelect)
    expect(promotion.props('disabled')).toBe(false)
    expect(promotion.text()).toContain('Fixture group / #99')
    expect(client.put).not.toHaveBeenCalled()
  })

  it('renders bilingual policy controls and saves current revision through step-up', async () => {
    let resolveConfig!: (value: { data: AutomationConfig }) => void
    client.get.mockReturnValueOnce(new Promise(resolve => { resolveConfig = resolve }))
    const view = open('zh')
    await nextTick()
    expect(view.text()).toContain('加载中')
    resolveConfig({ data: config })
    await flushPromises()
    expect(view.text()).toContain('账号自动化')
    expect(view.text()).toContain('探针准入')
    expect(button(view, '保存策略').attributes()).toHaveProperty('disabled')
    await view.get('input[aria-label="OAuth · 启用"]').setValue(true)
    client.put.mockRejectedValueOnce({ status: 403, reason: 'STEP_UP_REQUIRED' })
    client.put.mockImplementationOnce(async (_url, body) => ({ data: { ...body, revision: 1 } }))
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(view.text()).toContain('Verify test session')
    await button(view, 'Verify test session').trigger('click')
    await flushPromises()
    expect(client.put).toHaveBeenCalledTimes(2)
    expect(client.put.mock.calls[0]).toEqual(client.put.mock.calls[1])
    expect(client.put.mock.calls[0][0]).toBe('/admin/ops-automation/config')
    expect(client.put.mock.calls[0][1]).toMatchObject({ revision: 0, timer_enabled: false,
      templates: [expect.objectContaining({ auth_type: 'oauth', enabled: true }), ...configTemplateRemainder()] })
    expect(view.text()).toContain('策略已保存。')
  })

  it('filters and paginates accounts while maintaining a recoverable plan-list error', async () => {
    let first = true
    client.get.mockImplementation(async (url: string, { params } = {}) => {
      if (url.endsWith('/plans') && first) {
        first = false
        throw new Error('synthetic read failure')
      }
      if (url.endsWith('/accounts')) return result(params?.page === 2 ? [] : [account], params?.page ?? 1, 2)
      if (url.endsWith('/config')) return { data: config }
      if (url.endsWith('/options')) return { data: { groups: [], banks: [] } }
      return result([])
    })
    const view = open()
    await button(view, 'Schedules').trigger('click')
    await flushPromises()
    expect(view.get('[role=alert]').text()).toContain('Could not load automation data.')
    await button(view, 'Retry').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('No records match the current filters.')
    await view.get('input[type=search]').setValue('Synthetic')
    await view.findAll('form')[0].trigger('submit')
    await flushPromises()
    expect(client.get).toHaveBeenCalledWith('/admin/ops-automation/accounts', expect.objectContaining({ params: expect.objectContaining({ search: 'Synthetic', page: 1 }) }))
    await button(view, 'Next test page').trigger('click')
    await flushPromises()
    expect(client.get).toHaveBeenCalledWith('/admin/ops-automation/accounts', expect.objectContaining({ params: expect.objectContaining({ search: 'Synthetic', page: 2 }) }))
    expect(view.text()).not.toContain(account.name)
  })

  it('requires a current preview and explicit confirmation before persisting a plan', async () => {
    const view = open()
    await button(view, 'Schedules').trigger('click')
    await flushPromises()
    await button(view, 'Select').trigger('click')
    client.post.mockResolvedValueOnce({ data: ready })
    const previewForm = view.findAll('form')[1]
    await previewForm.trigger('submit')
    await flushPromises()
    expect(view.text()).toContain('Execution preview')
    expect(view.text()).toContain('UTC')
    expect(view.text()).toContain('New upstream requests')
    expect(button(view, 'Save plan').attributes()).toHaveProperty('disabled')
    expect(client.post).toHaveBeenCalledTimes(1)
    await previewForm.get('input[type=number]').setValue(25)
    expect(view.text()).not.toContain('Execution preview')
    client.post.mockResolvedValueOnce({ data: { ...ready, can_save: false, confirmation: '', reason: 'last_candidate', group_risks: [2] } })
    await previewForm.trigger('submit')
    await flushPromises()
    expect(view.text()).toContain('last available candidate')
    expect(view.findAll('button').some(item => item.text() === 'Save plan')).toBe(false)
    client.post.mockResolvedValueOnce({ data: ready }).mockResolvedValueOnce({ data: { id: 3 } })
    await previewForm.trigger('submit')
    await flushPromises()
    await view.get('input[type=checkbox]').setValue(true)
    await button(view, 'Save plan').trigger('click')
    await flushPromises()
    expect(client.post).toHaveBeenLastCalledWith('/admin/ops-automation/plans', expect.objectContaining({
      account_id: account.id, schedule: expect.objectContaining({ after_minutes: 25 }),
      issued_at: ready.issued_at, confirmation: ready.confirmation, confirm: true,
    }))
    expect(view.text()).toContain('Pause plan saved.')
  })

  it('shows audit results and sends validated filters', async () => {
    client.get.mockImplementation(async (url: string) => {
      if (url.endsWith('/config')) return { data: config }
      if (url.endsWith('/options')) return { data: { groups: [], banks: [] } }
      return result([{ id: 1, action: 'promotion_applied', account_id: 7, plan_id: null, actor_id: null,
        previous_concurrency: 2, new_concurrency: 3, policy_revision: 1, created_at: ready.issued_at }])
    })
    const view = open()
    await button(view, 'Audit log').trigger('click')
    await flushPromises()
    expect(view.text()).toContain('Raised concurrency')
    expect(view.text()).toContain('2 → 3')
    await view.get('input[inputmode=numeric]').setValue('invalid')
    await view.get('form').trigger('submit')
    expect(view.get('[role=alert]').text()).toContain('Check the values')
    await view.get('input[inputmode=numeric]').setValue('7')
    await view.get('select').setValue('promotion_applied')
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith('/admin/ops-automation/audit', expect.objectContaining({ params: {
      page: 1, page_size: 20, account_id: 7, action: 'promotion_applied',
    } }))
  })
})

function configTemplateRemainder() {
  return ['apikey', 'setup-token', 'upstream', 'bedrock', 'service_account'].map(auth_type => expect.objectContaining({ auth_type, enabled: false }))
}
