import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { i18n, loadScopes } from '@/i18n/runtime'
import type { ProbePlan, ProbeRun } from '../api'
import ProbeVerdict from '../ProbeVerdict.vue'

const instant = '2030-01-01T00:10:00Z'
const started = '2030-01-01T00:08:00Z'
const held = '2030-01-01T00:03:00Z'
const plan: ProbePlan = {
  model: 'alias', bank_id: 4, enabled: true, interval_minutes: 17, next_run_at: null,
  revision: 1, paused_reason: '', guard_enabled: true, isolated: false, correct_streak: 0, wrong_streak: 0
}
const isolated = { ...plan, isolated: true, isolated_at: held, correct_streak: 1 }
const run: ProbeRun = {
  id: 2, account_id: 1, bank_id: 4, model: 'alias', actual_model: 'text-model', format: 'responses',
  status: 'passed', guard_action: '', source: 'scheduled', draw_no: 2, started_at: started,
  first_token_ms: null, duration_ms: null, error_code: '', bank_name: '推理题', bank_version: 'v1',
  bank_revision: 1, reviewed_at: null, category: '', output: '4',
  question: { code: 'sum', title: 'Addition', prompt: '2 + 2', answer: '4' }
}
const originalLocale = i18n.global.locale.value
const notice = '[data-test="probe-isolation"]'
function render(props: Partial<InstanceType<typeof ProbeVerdict>['$props']> = {}) {
  return mount(ProbeVerdict, {
    props: { history: [run], plan, ...props },
    global: { plugins: [i18n] }
  })
}

enableAutoUnmount(afterEach)
beforeAll(async () => {
  await Promise.all([loadScopes('zh', ['core']), loadScopes('en', ['core'])])
})
beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date(instant))
  i18n.global.locale.value = 'zh'
})
afterEach(() => {
  vi.useRealTimers()
  i18n.global.locale.value = originalLocale
})

describe('ProbeVerdict', () => {
  it('shows the latest actual model, bank and source without adding controls or isolation styling', async () => {
    const view = render({ accountType: 'apikey', history: [run, { ...run, id: 1, status: 'incorrect' }] })
    expect(view.text()).toContain('API Key · 系统抽题 · text-model / 推理题')
    expect(view.text()).toContain('判定：正常 · 2分钟前')
    expect(view.text()).toContain('每 17 分钟检测一次')
    expect(view.find('button, input, a, select, textarea').exists()).toBe(false)
    expect(view.html()).not.toContain('amber')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(view.get('time').text()).toBe('3分钟前')
    await view.setProps({ plan: null, accountType: 'oauth', history: [{ ...run, source: 'manual', actual_model: '' }] })
    expect(view.text()).toContain('OAuth · 手动检测 · alias / 推理题')
    expect(view.text()).not.toContain('分钟检测一次')
  })

  it('uses the current hold and server streak, not the latest pass or the number of visible passes', async () => {
    const view = render({ plan: isolated, history: [run, { ...run, id: 1 }] })
    expect(view.text()).toContain('判定：疑似降智 · 2分钟前')
    expect(view.text()).not.toContain('正常')
    expect(view.get(notice).text()).toBe('已暂停优先调度（仅保底） · 7分钟前。连续答对 3 次恢复，还需 2 次')
    expect(view.findAll('time').map(t => t.attributes('datetime'))).toEqual([started, held])
    await view.setProps({ plan: { ...isolated, correct_streak: 2 } })
    expect(view.get(notice).text()).toContain('还需 1 次')
    await view.setProps({ plan: { ...plan, correct_streak: 3 } })
    expect(view.text()).toContain('判定：正常')
    expect(view.find(notice).exists()).toBe(false)
  })

  it('matches the whole pool and requested model, but names only the bank actually drawn', async () => {
    const single = { ...run, bank_id: 9, source: 'manual' as const, bank_name: 'Single' }
    const second = { ...run, bank_ids: [4, 9], bank_id: 9, bank_name: 'Second' }
    const unrelated = [
      single, { ...single, bank_ids: [9] }, { ...single, bank_ids: [4, 8, 9] },
      { ...single, bank_ids: [8, 9] }, { ...second, model: 'different', bank_name: 'Unrelated' }
    ]
    const history = [...unrelated, second, run]
    const view = render({ history, plan: { ...isolated, bank_ids: [4, 9] } })
    expect(view.text()).toContain('系统抽题 · text-model / Second')
    expect(view.text()).not.toMatch(/Single|Unrelated|正常/)
    await view.setProps({ history: [...unrelated, { ...run, bank_ids: [4, 9], source: 'manual' }] })
    expect(view.text()).toContain('手动检测 · text-model / 推理题')
    await view.setProps({ history: unrelated })
    expect(view.text()).not.toMatch(/Single|手动检测|正常|2分钟前/)
    expect(view.text()).toContain('疑似降智')
  })

  it('matches older single-bank snapshots in either direction', async () => {
    const view = render({ plan: { ...isolated, bank_ids: [4] } })
    expect(view.text()).toContain('推理题')
    await view.setProps({ history: [{ ...run, bank_ids: [4] }] })
    await view.setProps({ plan: isolated })
    expect(view.text()).toContain('推理题')
    await view.setProps({ history: [{ ...run, bank_ids: [4, 9] }] })
    expect(view.text()).not.toContain('推理题')
  })

  it('keeps an unrelated schedule separate from the latest manual result when not isolated', async () => {
    const manual: ProbeRun = { ...run, source: 'manual', status: 'incorrect' }
    const view = render({ plan: { ...plan, bank_ids: [4, 9] }, history: [manual] })
    expect(view.text()).toContain('判定：答案不符')
    expect(view.text()).toContain('另有计划：每 17 分钟检测一次')
    await view.setProps({ history: [{ ...manual, bank_ids: [4, 9] }] })
    expect(view.text()).not.toContain('另有计划')
    expect(view.text()).toContain('每 17 分钟检测一次')
  })

  it.each([
    { ...plan, wrong_streak: 1 },
    { ...plan, guard_enabled: false, wrong_streak: 2 },
    { ...isolated, guard_enabled: false },
    null
  ])('reports mismatches without inferring isolation from streaks or historical actions (%#)', saved => {
    const view = render({ plan: saved, history: [{ ...run, status: 'incorrect', guard_action: 'isolated' }] })
    expect(view.text()).toContain('判定：答案不符')
    expect(view.text()).not.toMatch(/降智|隔离|保底|恢复/)
    expect(view.html()).not.toContain('amber')
  })

  it.each([
    ['error', '请求失败'], ['running', '检测中'], ['unknown', '待核对']
  ] as const)('does not grade a %s run as a model failure or fall back to an older pass', (status, result) => {
    const view = render({ history: [{ ...run, status }, run] })
    expect(view.get('strong').text()).toBe('判定：' + result)
    expect(view.html()).not.toContain('amber')
    if (status === 'unknown') expect(view.text()).not.toContain('每 17 分钟')
  })

  it('separates a paused review from a retained hold and does not promise automatic recovery', async () => {
    const unknown = { ...run, status: 'unknown' as const, source: 'manual' as const, bank_id: 10 }
    const view = render({ history: [unknown], plan: { ...isolated, enabled: false, paused_reason: 'unknown_result' } })
    expect(view.text()).toContain('判定：待核对')
    expect(view.text()).toContain('定时检测已暂停')
    expect(view.get(notice).text()).toContain('仅保底')
    expect(view.text()).not.toMatch(/降智|正常|还需|每 17 分钟/)
    await view.setProps({ history: [{ ...unknown, reviewed_at: instant }], plan: null })
    expect(view.text()).toContain('已核对')
    expect(view.text()).not.toMatch(/待核对|正常|仅保底/)
  })

  it('never describes manual stops as standby or a paused schedule as active', async () => {
    const view = render({ schedulable: false, plan: isolated })
    expect(view.text()).toContain('账号已停调')
    expect(view.text()).not.toMatch(/保底|恢复|每 17 分钟|正常/)
    await view.setProps({ schedulable: true, plan: { ...plan, paused_reason: 'bank_missing', enabled: false } })
    expect(view.text()).toContain('定时检测已暂停')
    expect(view.text()).not.toMatch(/保底|降智|每 17 分钟/)
    await view.setProps({ plan: { ...plan, enabled: false, guard_enabled: false } })
    expect(view.text()).not.toMatch(/暂停|每 17 分钟/)
  })

  it('distinguishes a held but inactive plan from an unavailable account', async () => {
    const inactive = { ...isolated, enabled: false, next_run_at: null }
    const view = render({ plan: inactive })
    expect(view.text()).toContain('定时检测已暂停')
    expect(view.text()).toContain('仅保底')
    expect(view.text()).not.toMatch(/还需|每 17 分钟|正常/)
    await view.setProps({ plan: { ...inactive, paused_reason: 'account_unavailable' } })
    expect(view.text()).not.toMatch(/保底|恢复|正常/)
    await view.setProps({ plan: { ...plan, enabled: false, paused_reason: 'unknown_result' }, history: [] })
    expect(view.text()).toContain('判定：待核对')
    expect(view.find('time').exists()).toBe(false)
  })

  it('omits missing metadata and does not borrow a run time for isolation or show invalid progress', async () => {
    const view = render({ history: [], plan: null })
    expect(view.text()).toBe('判定：未检测')
    await view.setProps({ history: [run], plan: { ...isolated, isolated_at: null } })
    expect(view.get(notice).find('time').exists()).toBe(false)
    await view.setProps({
      history: [{ ...run, started_at: 'invalid' }],
      plan: { ...isolated, isolated_at: '2031-01-01T00:00:00Z', correct_streak: -1, interval_minutes: 0 }
    })
    expect(view.find('time').exists()).toBe(false)
    expect(view.text()).not.toMatch(/还需|分钟|NaN/)
  })

  it('switches both the summary and relative times to English, keeping long bank names plain text', async () => {
    const name = '<b>' + 'x'.repeat(50) + '</b>'
    const view = render({ plan: isolated, history: [{ ...run, bank_name: name, source: 'manual' }] })
    i18n.global.locale.value = 'en'
    await nextTick()
    expect(view.text()).toContain('Manual probe · text-model / ' + name)
    expect(view.find('b').exists()).toBe(false)
    expect(view.text()).toContain('Verdict: Possible degradation · 2m ago')
    expect(view.text()).toContain('Every 17 minutes')
    expect(view.get(notice).text()).toContain('fallback only) · 7m ago')
    expect(view.get(notice).text()).toContain('2 more needed')
  })
})
