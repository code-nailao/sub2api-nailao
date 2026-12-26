import { afterEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { computed, nextTick, ref, shallowRef } from 'vue'
import zh from '@/i18n/locales/zh/admin/accounts'
import AccountListTable from '../../AccountListTable.vue'
import type { AccountList } from '../../useAccountList'
import type { AccountDialogs } from '../../useAccountDialogs'
import type { AccountRowActions } from '../../useAccountRowActions'
import type { QualityVisibilityRow } from '../visibilityApi'
import type { ProbePoint } from '../api'

vi.mock('@/stores/app', () => ({ useAppStore: () => ({}) }))
enableAutoUnmount(afterEach)

const empty: QualityVisibilityRow = {
  recent: [], metrics: null, scheduled: false, paused_reason: '', next_run_at: null,
  guard_enabled: false, isolated: false, wrong_streak: 0, correct_streak: 0
}
const point: ProbePoint = {
  status: 'unknown', started_at: '2099-01-01T00:00:00Z', model: 'fixture', first_token_ms: null, duration_ms: null
}
const hidden = { ...empty, probe_hidden: true, metrics_hidden: true }

function render(summary?: QualityVisibilityRow) {
  const row = { id: 1, platform: 'openai', name: 'Fixture', type: 'oauth', schedulable: true }
  const rows = shallowRef<Record<number, QualityVisibilityRow>>(summary ? { 1: summary } : {})
  const metricsUnavailable = ref(false)
  const reload = vi.fn()
  const quality = {
    rows, errors: ref(new Set()), metrics: {
      rows: computed(() => rows.value[1] ? { 1: { ...rows.value[1], unavailable: metricsUnavailable.value } } : {}),
      windowHours: ref(6), loading: ref(false), loadingIds: ref(new Set<number>()),
      errors: ref(new Set<number>()), failed: ref(false), refresh: vi.fn(), retry: vi.fn()
    },
    loading: ref(!summary), failed: ref(false), metricsUnavailable, reload
  }
  const visible = ref(true)
  const list = {
    accounts: ref([row]), groups: ref([]), loading: ref(false), filterPending: ref(false),
    columns: { cols: ref([]), isColumnVisible: () => visible.value }, quality,
    selection: {}, rates: {}, usage: {}
  } as unknown as AccountList
  const open = vi.fn()
  const dialogs = { active: ref(), open } as unknown as AccountDialogs
  const view = mount(AccountListTable, {
    props: { list, dialogs, actions: {} as AccountRowActions },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'zh', messages: { zh: { admin: zh } } })],
      stubs: {
        DataTable: {
          props: ['data'],
          template: '<div><slot name="cell-name" :row="data[0]" :value="data[0].name" />' +
            '<div id="metrics"><slot name="cell-quality_metrics" :row="data[0]" /></div></div>'
        }
      }
    }
  })
  return { view, row, open, quality, visible }
}

describe('account quality row visibility', () => {
  const badge = '[data-test="account-quality-probe"]'

  it('leaves excluded metrics empty, including before the first snapshot and during errors or refreshes', async () => {
    const { view, quality } = render()
    const metrics = view.get('#metrics')
    expect(metrics.element.firstElementChild?.childElementCount).toBe(0)
    quality.rows.value = { 1: hidden }
    await nextTick()
    expect(view.find(badge).exists()).toBe(false)
    expect(metrics.element.firstElementChild?.childElementCount).toBe(0)
    quality.loading.value = false
    quality.failed.value = true
    quality.metricsUnavailable.value = true
    quality.metrics.errors.value = new Set([1])
    await nextTick()
    expect(metrics.element.firstElementChild?.childElementCount).toBe(0)
    expect(view.find('button').exists()).toBe(false)
  })

  it('keeps independent flags and honors existing column preferences and responses without flags', async () => {
    const { view, quality, visible } = render(empty)
    expect(view.get(badge).text()).toContain(zh.accounts.quality.empty)
    expect(view.get('#metrics').text()).toBe('—')
    quality.rows.value = { 1: { ...empty, probe_hidden: true } }
    quality.metricsUnavailable.value = true
    await nextTick()
    expect(view.find(badge).exists()).toBe(false)
    await view.get('#metrics button').trigger('click')
    expect(quality.metrics.retry).toHaveBeenCalledWith(1)
    expect(quality.metrics.refresh).not.toHaveBeenCalled()
    quality.rows.value = { 1: { ...empty, metrics_hidden: true } }
    await nextTick()
    expect(view.get('#metrics').text()).toBe('')
    expect(view.find(badge).exists()).toBe(true)
    visible.value = false
    await nextTick()
    expect(view.find(badge).exists()).toBe(false)
  })

  it.each([
    { scheduled: true }, { paused_reason: 'unknown_result' }, { paused_reason: 'bank_missing' },
    { isolated: true }, { recent: [point] }, { recent: [{ ...point, status: 'running' as const }] }
  ])('keeps management and review actions accessible for %o even on a failed refresh', async state => {
    const { view, row, open, quality } = render({ ...hidden, ...state })
    quality.failed.value = true
    await nextTick()
    await view.get(badge).trigger('click')
    expect(open).toHaveBeenCalledWith({ kind: 'probe', account: row })
    expect(view.get('#metrics').text()).toBe('')
  })

  it('does not mistake an already reviewed result for an open review', () => {
    const { view } = render({ ...hidden, recent: [{ ...point, reviewed: true }] })
    expect(view.find(badge).exists()).toBe(false)
  })
})
