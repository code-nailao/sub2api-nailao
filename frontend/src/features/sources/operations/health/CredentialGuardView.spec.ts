import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import CredentialGuardView from './CredentialGuardView.vue'
import type { HealthAccount, HealthEvent, HealthGroup } from './api'

const { api } = vi.hoisted(() => ({
  api: { get: vi.fn(), put: vi.fn(), post: vi.fn() },
}))
vi.mock('@/api/client', () => ({ apiClient: api }))

const locale = ref('en')
vi.mock('vue-i18n', async (original) => ({
  ...await original<typeof import('vue-i18n')>(),
  useI18n: () => ({ locale, t: (key: string) => key }),
}))

const endpoint = '/admin/credential-guard'
const policy = { mode: 'inherit', interval_minutes: 60, pause_on_invalid: false, revision: 0 } as const
const account: HealthAccount = {
  account_id: 1, platform: 'fixture-a', group_ids: [1], policy,
  effective_policy: { ...policy, mode: 'off' }, schedulable: true,
  state: 'unknown', reason: 'not_checked', upstream_auth: 'unknown',
  evidence_source: 'local_account_metadata', observed_at: null, configured_expires_at: null, next_check_at: null,
  pause_possible: false, last_action_kind: '', last_action_result: '',
}
const group: HealthGroup = { group_id: 1, policy: { ...policy, mode: 'off' } }
const event: HealthEvent = {
  id: 1, account_id: 1, group_id: null, actor_id: 1, kind: 'manual_check',
  previous_state: 'unknown', state: 'healthy', reason: 'local_config_current',
  result: null, policy_mode: null, interval_minutes: null, pause_on_invalid: null,
  policy_revision: null, created_at: '2024-01-01T00:00:00Z',
}
const response = <T,>(items: T[], total = items.length) => ({ data: { items, total } })
const deferred = <T,>() => {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { resolve, promise }
}
const view = () => mount(CredentialGuardView, {
  global: {
    stubs: {
      AppLayout: { template: '<main><slot /></main>' },
      BaseDialog: { props: ['show'], template: '<div v-if="show" role="dialog"><slot /><slot name="footer" /></div>' },
      ConfirmDialog: { props: ['show'], template: '<button v-if="show" data-confirm @click="$emit(\'confirm\')">Confirm</button>' },
      Pagination: { template: '<button data-next @click="$emit(\'update:page\', 2)">Next</button>' },
      TotpStepUpDialog: {
        props: ['controller'],
        template: '<div v-if="controller.visible.value"><button data-verified @click="controller.onVerified()">Verify</button><button data-cancel-stepup @click="controller.onCancel()">Cancel</button></div>',
      },
      Icon: true,
    },
  },
})
function button(wrapper: ReturnType<typeof view>, name: string) {
  const item = wrapper.findAll('button').find(item => item.text() === name)
  if (!item) throw new Error('Missing button ' + name)
  return item
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  locale.value = 'en'
  localStorage.clear()
  api.get.mockImplementation(async (path: string) => {
    if (path === endpoint + '/groups') return response([group])
    if (path === endpoint + '/events') return response([event])
    return response([account], 42)
  })
  api.put.mockResolvedValue({ data: { changed: 1 } })
  api.post.mockResolvedValue({ data: { state: 'healthy', reason: 'local_config_current' } })
})

describe('Credential guard', () => {
  it('shows loading, an empty state, and a recoverable list error', async () => {
    const pending = deferred<ReturnType<typeof response<HealthAccount>>>()
    api.get.mockReturnValueOnce(pending.promise)
    const wrapper = view()
    expect(wrapper.text()).toContain('Loading…')
    pending.resolve(response([]))
    await flushPromises()
    expect(wrapper.text()).toContain('No accounts match the filters')

    api.get.mockRejectedValueOnce({ message: 'internal fixture' })
    await button(wrapper, 'Refresh').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('Could not load')
    expect(wrapper.text()).not.toContain('internal fixture')
    await button(wrapper, 'Retry').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('No observation')
  })

  it('paginates using the service and applies account, group, platform and state together', async () => {
    const wrapper = view()
    await flushPromises()
    await wrapper.get('[data-next]').trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint, expect.objectContaining({
      params: expect.objectContaining({ page: 2 }),
    }))
    await wrapper.get('input[aria-label="Account ID"]').setValue('1')
    await wrapper.get('input[aria-label="Group ID"]').setValue('2')
    await wrapper.get('select[aria-label="Platform"]').setValue('other')
    await wrapper.get('select[aria-label="Local status"]').setValue('expired')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint, expect.objectContaining({
      params: expect.objectContaining({ account_id: 1, group_id: 2, platform: 'other', state: 'expired', page: 1 }),
    }))
    await wrapper.get('input[aria-label="Account ID"]').setValue('-1')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.get('[role="alert"]').text()).toContain('positive integer')
    expect(api.get).toHaveBeenCalledTimes(3)
  })

  it('ignores a stale account response after switching tabs and displays group audit separately', async () => {
    const pending = deferred<ReturnType<typeof response<HealthAccount>>>()
    api.get.mockReturnValueOnce(pending.promise)
    const wrapper = view()
    await button(wrapper, 'Groups').trigger('click')
    await flushPromises()
    pending.resolve(response([{ ...account, platform: 'stale-fixture' }]))
    await flushPromises()
    expect(wrapper.text()).not.toContain('stale-fixture')
    expect(wrapper.text()).toContain('Interval (minutes)')
    await button(wrapper, 'History').trigger('click')
    await flushPromises()
    expect(api.get).toHaveBeenLastCalledWith(endpoint + '/events', expect.objectContaining({
      params: expect.objectContaining({ group_id: 1 }),
    }))
  })

  it('sets selected group policies atomically and keeps automatic scheduling opt-in', async () => {
    const wrapper = view()
    await flushPromises()
    await button(wrapper, 'Groups').trigger('click')
    await flushPromises()
    await wrapper.get('input[aria-label="Select this page"]').setValue(true)
    await button(wrapper, 'Configure selected (1)').trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    await dialog.get('select').setValue('on')
    await dialog.get('input[type="number"]').setValue('15')
    expect((dialog.get('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(false)
    await dialog.get('form').trigger('submit')
    await flushPromises()
    expect(api.put).toHaveBeenCalledWith(endpoint + '/policies', {
      scope: 'group', mode: 'on', targets: [{ id: 1, revision: 0 }], interval_minutes: 15, pause_on_invalid: false,
    })
    expect(wrapper.text()).toContain('Policies updated · 1')
  })

  it('keeps policy edits open on conflicts and requires step-up for local checks', async () => {
    api.put.mockRejectedValueOnce({ reason: 'HEALTH_REVISION_CONFLICT' })
    api.post.mockRejectedValueOnce({ reason: 'STEP_UP_REQUIRED' })
    const wrapper = view()
    await flushPromises()
    await button(wrapper, 'Configure').trigger('click')
    await wrapper.get('#health-policy-form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="dialog"]').text()).toContain('These policies changed')
    await button(wrapper, 'Cancel').trigger('click')
    await button(wrapper, 'Check now').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(1)
    await wrapper.get('[data-verified]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenCalledTimes(2)
    expect(api.post).toHaveBeenLastCalledWith(endpoint + '/accounts/1/check')
    expect(wrapper.text()).toContain('Check result · Local configuration current')
  })

  it('requires confirmation to restore and distinguishes a skipped scheduling change', async () => {
    api.get.mockResolvedValue(response([{ ...account, pause_possible: true, last_action_kind: 'pause', last_action_result: 'applied' }]))
    api.post.mockResolvedValueOnce({ data: { state: 'healthy', scheduling_result: 'skipped' } })
    const wrapper = view()
    await flushPromises()
    await button(wrapper, 'Restore scheduling').trigger('click')
    expect(api.post).not.toHaveBeenCalled()
    await wrapper.get('[data-confirm]').trigger('click')
    await flushPromises()
    expect(api.post).toHaveBeenLastCalledWith(endpoint + '/accounts/1/restore')
    expect(wrapper.text()).toContain('Restoration was skipped')
    expect(wrapper.text()).not.toContain('pause released')
  })

  it('renders Chinese and avoids retrying an unconfirmed restore', async () => {
    locale.value = 'zh-CN'
    api.get.mockResolvedValue(response([{ ...account, pause_possible: true, last_action_kind: 'restore', last_action_result: 'unconfirmed' }]))
    const wrapper = view()
    await flushPromises()
    expect(wrapper.text()).toContain('凭证巡检')
    expect(wrapper.text()).toContain('上游认证状态为未知')
    expect(wrapper.text()).toContain('结果未确认')
    expect(wrapper.text()).not.toContain('恢复调度')
    expect(api.post).not.toHaveBeenCalled()
  })
})
