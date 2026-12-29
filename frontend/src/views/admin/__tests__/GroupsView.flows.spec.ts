import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { VueDraggable } from 'vue-draggable-plus'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import type { AdminGroup, GroupPlatform } from '@/types'
import GroupsView from '../GroupsView.vue'

const { groups, accounts, showError, nextStep } = vi.hoisted(() => ({
  groups: {
    list: vi.fn(), getAll: vi.fn(), create: vi.fn(), update: vi.fn(), delete: vi.fn(),
    getModelAllowlistCandidates: vi.fn(), getUsageSummary: vi.fn(), getCapacitySummary: vi.fn(),
    getLiveCapability: vi.fn(), updateSortOrder: vi.fn(), listCompositeRoutes: vi.fn(),
    createCompositeRoute: vi.fn(), updateCompositeRoute: vi.fn(), deleteCompositeRoute: vi.fn(),
    previewCompositeRoute: vi.fn()
  },
  accounts: { list: vi.fn(), getById: vi.fn() },
  showError: vi.fn(),
  nextStep: vi.fn()
}))

vi.mock('@/api/admin/accounts', () => ({ list: async () => ({ items: [], total: 0 }) }))
vi.mock('@/api/admin', () => ({ adminAPI: { groups, accounts } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))
vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({ isCurrentStep: (step: string) => step === '[data-tour="group-form-submit"]', nextStep })
}))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))

const group = (overrides: Partial<AdminGroup> = {}) => ({
  id: 12, platform: 'anthropic', name: 'Primary', status: 'active', rate_multiplier: 1,
  subscription_type: 'standard', fallback_group_id_on_invalid_request: null,
  account_count: 1, sort_order: 20, ...overrides
})

function page(items: ReturnType<typeof group>[]) {
  return { items, total: items.length, page: 1, page_size: 20, pages: 1 }
}

async function mountView(...items: ReturnType<typeof group>[]) {
  groups.list.mockResolvedValue(page(items))
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/admin/groups', component: GroupsView }]
  })
  await router.push('/admin/groups')
  const wrapper = mount(GroupsView, {
    attachTo: document.body,
    global: {
      plugins: [createPinia(), router],
      stubs: {
        AppLayout: { template: '<main><slot /></main>' },
        teleport: true,
        Icon: true, PlatformIcon: true, GroupRateMultipliersModal: true, GroupRPMOverridesModal: true
      }
    }
  })
  await flushPromises()
  return wrapper
}

type View = Awaited<ReturnType<typeof mountView>>

function button(view: View, label: string) {
  const result = view.findAll('button').find(item => item.text() === label)
  if (!result) throw new Error('Missing button ' + label)
  return result
}

async function selectPlatform(view: View, platform: GroupPlatform) {
  await view.get('[data-tour="group-form-platform"] button[aria-haspopup="listbox"]').trigger('click')
  const label = GROUP_PLATFORM_OPTIONS.find(item => item.value === platform)?.label
  const option = view.findAll('[role="option"]').find(item => item.text() === label)
  if (!option) throw new Error('Missing platform ' + platform)
  await option.trigger('click')
  await flushPromises()
}

async function createGroup(view: View) {
  await view.get('[data-tour="groups-create-btn"]').trigger('click')
  await view.get('[data-tour="group-form-name"]').setValue('Draft')
  await flushPromises()
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  groups.getLiveCapability.mockResolvedValue({ supported: false })
  groups.getModelAllowlistCandidates.mockResolvedValue([])
  groups.getUsageSummary.mockResolvedValue([])
  groups.getCapacitySummary.mockResolvedValue([])
})

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

describe('group editor request boundaries', () => {
  it.each([0.0001, 0.3333, 0.375, 999999.9999, 0])('edits a tool and clears another at a saved group rate of %s', async rate => {
    const item = group({
      platform: 'deepseek', rate_multiplier: rate,
      deepseek_tools: { enabled: true, auto_inject: false, fetch_price_per_1k: null },
      model_pricing: [
        { platform: 'deepseek', models: ['deepseek-tools-search'], billing_mode: 'tool', tool_price: 6, tool_unit: 'per_1k_requests' },
        { platform: 'deepseek', models: ['deepseek-tools-fetch'], billing_mode: 'tool', tool_price: 4, tool_unit: 'per_1k_requests' },
        { platform: 'deepseek', models: ['deepseek-tools-asr'], billing_mode: 'tool', tool_price: 1, tool_unit: 'per_hour' }
      ]
    })
    const view = await mountView(item)
    await button(view, 'common.edit').trigger('click')
    await flushPromises()
    const form = view.get<HTMLFormElement>('#edit-group-form')
    await form.get('[data-testid=price-search]').setValue('0.00001')
    await form.get('[data-testid=price-ocr]').setValue('0')
    await form.get('[data-testid=price-asr]').setValue('')
    expect(form.element.checkValidity()).toBe(true)
    await view.get('[data-tour=group-form-submit]').trigger('click')
    await flushPromises()
    expect(groups.update).toHaveBeenCalledTimes(1)
    const saved = groups.update.mock.calls[0][1]
    expect(saved.rate_multiplier).toBe(rate === 0 ? undefined : rate)
    expect(saved.model_pricing.map((entry: {tool_price: number}) => entry.tool_price)).toEqual([0.00001, 4, 0])
  })

  it.each(['0', '-1', '0.00001', '1.00001', '1000000'])('blocks invalid group rate %s even with programmatic submit', async rate => {
    const view = await mountView()
    await createGroup(view)
    const form = view.get<HTMLFormElement>('#create-group-form')
    await form.get('[data-tour=group-form-multiplier]').setValue(rate)
    expect(form.element.checkValidity()).toBe(false)
    await form.trigger('submit')
    expect(groups.create).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.groups.ratePrecision')
  })

  it.each([
    ['', null, null],
    ['0', 0, '$0'],
    ['0.345', 0.345, '$0.69'],
  ] as const)('previews rates and submits media overrides on create (8K: %j)', async (input, imagePrice, preview) => {
    const view = await mountView()
    await createGroup(view)
    await selectPlatform(view, 'grok')
    await view.get('[data-tour="group-form-multiplier"]').setValue('2')
    await view.get('#image_price_1k').setValue('0.123')
    await view.get('#image_price_8k').setValue(input)
    if (preview === null) expect(view.text()).not.toContain('8K:')
    else expect(view.text()).toContain('8K: ' + preview)
    await view.get('#video_price_720p').setValue('0')
    await view.get('#create-audio-tts-price').setValue('0.37')
    await view.get('#create-search-price').setValue('2')
    await view.get('#create-search-price').setValue('')
    expect(view.text()).toContain('1K: $0.246')
    expect(view.text()).toContain('720p: $0')
    expect(view.get('[data-tour="group-form-submit"]').attributes('form')).toBe('create-group-form')
    await view.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(groups.create).toHaveBeenCalledTimes(1)
    const payload = groups.create.mock.calls[0][0]
    expect(payload).toMatchObject({
      platform: 'grok', rate_multiplier: 2, allow_image_generation: true,
      image_price_1k: 0.123, image_price_8k: imagePrice,
      video_price_720p: 0, search_price_per_1k: null, audio_tts_price_per_million_chars: 0.37,
      codex_models_manifest_config: { enabled: false, account_ids: [] }
    })
    expect(payload).not.toHaveProperty('video_model_prices')
    expect(payload).not.toHaveProperty('status')
    expect(nextStep).toHaveBeenCalledWith(500)
    expect(groups.list).toHaveBeenCalledTimes(2)
  })

  it('sends explicit clears when editing, without mutating the original group', async () => {
    const item = group({
      platform: 'grok', search_price_per_1k: 1, video_price_480p: 2, image_price_4k: 3,
      image_price_8k: 0.4, image_rate_independent: true, image_rate_multiplier: 3,
      video_model_prices: { 'grok-imagine-video': { '480p': 1 }, 'future-model': { '720p': 4 } }
    })
    const view = await mountView(item)
    await button(view, 'common.edit').trigger('click')
    await flushPromises()
    expect(view.get('[data-tour="group-form-platform"] button').attributes('disabled')).toBeDefined()
    expect(view.get<HTMLInputElement>('#image_price_8k').element.value).toBe('0.4')
    expect(view.text()).toContain('8K: $1.2')
    for (const selector of ['#image_price_4k', '#image_price_8k', '#video_price_480p', '#edit-search-price',
      '[data-testid="edit-grok-video-price-grok-imagine-video-480p"]']) {
      await view.get(selector).setValue('')
    }
    expect(view.text()).not.toContain('8K:')
    await view.get('#edit-audio-stt-price').setValue('0')
    await view.get('#edit-group-form').trigger('submit')
    expect(groups.update).toHaveBeenCalledWith(item.id, expect.objectContaining({
      image_price_4k: -1, image_price_8k: -1, video_price_480p: -1,
      search_price_per_1k: -1, audio_stt_price_per_hour: 0,
      video_model_prices: { 'future-model': { '720p': 4 } }, fallback_group_id: 0,
      fallback_group_id_on_invalid_request: 0
    }))
    expect(item.image_price_8k).toBe(0.4)
    expect(item.video_model_prices?.['grok-imagine-video']['480p']).toBe(1)
    expect(nextStep).not.toHaveBeenCalled()
  })

  it('ignores stale candidates, blocks an empty selection and submits ordered custom models', async () => {
    const view = await mountView()
    await createGroup(view)
    let resolveOld!: (models: string[]) => void
    groups.getModelAllowlistCandidates
      .mockReturnValueOnce(new Promise<string[]>(resolve => { resolveOld = resolve }))
      .mockResolvedValueOnce(['current-model'])
    await selectPlatform(view, 'openai')
    await selectPlatform(view, 'gemini')
    resolveOld(['old-model'])
    await flushPromises()
    await view.get('[aria-label="admin.groups.modelAllowlist.title"]').trigger('click')
    expect(view.text()).not.toContain('old-model')
    await view.get('[aria-label="current-model"]').setValue(false)
    await view.get('#create-group-form').trigger('submit')
    expect(showError).toHaveBeenCalledWith('admin.groups.modelAllowlist.emptySelectionError')
    expect(groups.create).not.toHaveBeenCalled()
    const custom = view.get('[placeholder="admin.groups.modelAllowlist.customPlaceholder"]')
    await custom.setValue('allow-*')
    await custom.trigger('keydown.enter')
    await button(view, 'admin.groups.modelAllowlist.selectAll').trigger('click')
    const list = view.get('.max-h-64.overflow-y-auto')
    expect(list.text()).not.toContain('admin.groups.modelAllowlist.selectAll')
    await list.findAll('button')[1].trigger('click')
    await view.get('#create-group-form').trigger('submit')
    expect(groups.create).toHaveBeenCalledWith(expect.objectContaining({
      model_allowlist: { enabled: true, models: ['allow-*', 'current-model'] }
    }))
  })

  it('submits subscription quotas, peak hours and validated profit percentages without UI-only fields', async () => {
    const view = await mountView()
    await createGroup(view)
    await button(view, 'admin.groups.subscription.standard').trigger('click')
    await view.get('[role="listbox"]').findAll('[role="option"]')[1].trigger('click')
    expect(view.find('[data-tour="group-form-exclusive"]').exists()).toBe(false)
    await view.get('#daily_limit_usd').setValue('1.5')
    await view.get('#weekly_limit_usd').setValue('0')
    await view.get('#monthly_limit_usd').setValue('10')
    await view.get('#monthly_limit_usd').setValue('')
    for (const text of ['admin.groups.peakRate.enable', 'admin.groups.profitControl.enable']) {
      await view.findAll('label').find(label => label.text() === text)!.get('input').setValue(true)
    }
    const [start, end] = view.findAll('input[type="time"]')
    await start.setValue('09:00')
    await end.setValue('11:30')
    await view.get('[title="admin.groups.peakRate.multiplierHint"]').setValue('1.25')
    const margin = view.get('[title="admin.groups.profitControl.minMarginHint"]')
    await margin.setValue('90')
    await view.get('[title="admin.groups.profitControl.safetyBufferHint"]').setValue('12.5')
    await view.get('#create-group-form').trigger('submit')
    expect(groups.create).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith('admin.groups.profitControl.sumTooHigh')
    await margin.setValue('25')
    await view.get('#create-group-form').trigger('submit')
    const payload = groups.create.mock.calls[0][0]
    expect(payload).toMatchObject({
      subscription_type: 'subscription', is_exclusive: true,
      daily_limit_usd: 1.5, weekly_limit_usd: null, monthly_limit_usd: null,
      peak_rate_enabled: true, peak_start: '09:00', peak_end: '11:30', peak_rate_multiplier: 1.25,
      profit_control_enabled: true, profit_min_margin: 0.25, profit_safety_buffer: 0.125
    })
    expect(payload).not.toHaveProperty('profit_min_margin_percent')
    expect(payload).not.toHaveProperty('profit_safety_buffer_percent')
  })

  it('offers other eligible groups for account copy, permits mixed platforms for composite only', async () => {
    const view = await mountView(
      group(), group({ id: 13, name: 'Peer' }), group({ id: 14, name: 'Other', platform: 'gemini' }),
      group({ id: 15, name: 'Empty', account_count: 0 })
    )
    await button(view, 'common.edit').trigger('click')
    await flushPromises()
    const options = () => view.findAll('form select option').map(item => item.attributes('value'))
    expect(options()).toEqual(['', '13'])
    await view.get('form select').setValue('13')
    await view.get('#edit-group-form').trigger('submit')
    await flushPromises()
    expect(groups.update).toHaveBeenCalledWith(12, expect.objectContaining({ copy_accounts_from_group_ids: [13] }))
    await createGroup(view)
    expect(options()).toEqual(['', '12', '13'])
    await view.get('form select').setValue('12')
    await selectPlatform(view, 'composite')
    expect(options()).toContain('14')
    expect(options()).not.toContain('15')
    await view.get('form select').setValue('14')
    await view.get('#create-group-form').trigger('submit')
    expect(groups.create).toHaveBeenCalledWith(expect.objectContaining({ copy_accounts_from_group_ids: [14] }))
  })

  it('requires confirmation for unsupported Live and keeps exact messages mappings in the same draft', async () => {
    const view = await mountView()
    await createGroup(view)
    await selectPlatform(view, 'openai')
    const live = view.get('[aria-label="admin.groups.openaiLive.allow"]')
    await live.trigger('click')
    await flushPromises()
    expect(live.attributes('aria-checked')).toBe('false')
    await button(view, 'admin.groups.openaiLive.enableAnyway').trigger('click')
    expect(live.attributes('aria-checked')).toBe('true')
    await view.get('[aria-label="admin.groups.openaiMessages.allowDispatch"]').trigger('click')
    await view.get('#opus_mapped_model').setValue(' family ')
    await button(view, 'admin.groups.openaiMessages.addExactMapping').trigger('click')
    await view.get('[placeholder="admin.groups.openaiMessages.claudeModelPlaceholder"]').setValue(' from ')
    await view.get('[placeholder="admin.groups.openaiMessages.targetModelPlaceholder"]').setValue(' to ')
    await view.get('#create-group-form').trigger('submit')
    expect(groups.create).toHaveBeenCalledWith(expect.objectContaining({
      allow_live: true, allow_messages_dispatch: true,
      messages_dispatch_model_config: expect.objectContaining({
        opus_mapped_model: 'family', exact_model_mappings: { from: 'to' }
      })
    }))
  })
})

describe('group routing and list interactions', () => {
  it('separates routing searches by rule, cancels removed rows and clears cancelled drafts', async () => {
    const view = await mountView()
    await createGroup(view)
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const routing = '[aria-label="admin.groups.modelRouting.title"]'
    await view.get(routing).trigger('click')
    await button(view, 'admin.groups.modelRouting.addRule').trigger('click')
    await button(view, 'admin.groups.modelRouting.addRule').trigger('click')
    const [first, second] = view.findAll('.account-search-container input')
    accounts.list.mockReturnValueOnce(new Promise(() => {}))
      .mockResolvedValueOnce({ items: [{ id: 3, name: 'Selected' }] })
    await first.trigger('focus')
    await first.setValue('discard')
    await second.trigger('focus')
    await second.setValue('keep')
    await vi.advanceTimersByTimeAsync(300)
    expect(accounts.list).toHaveBeenCalledWith(1, 20, { platform: 'anthropic', search: 'keep' }, expect.anything())
    await view.findAll('[title="admin.groups.modelRouting.removeRule"]')[0].trigger('click')
    expect(accounts.list.mock.calls[0][3].signal.aborted).toBe(true)
    expect(view.find('.account-search-container button').exists()).toBe(false)
    const remaining = view.get<HTMLInputElement>('.account-search-container input')
    expect(remaining.element.value).toBe('keep')
    await remaining.trigger('focus')
    expect(view.get('.account-search-container button').text()).toContain('Selected')
    await view.get('.account-search-container button').trigger('click')
    await view.get('[placeholder="admin.groups.modelRouting.modelPatternPlaceholder"]').setValue(' family-* ')
    await view.get('#create-group-form').trigger('submit')
    await flushPromises()
    expect(groups.create).toHaveBeenCalledWith(expect.objectContaining({
      model_routing_enabled: true, model_routing: { 'family-*': [3] }
    }))
    await createGroup(view)
    expect(view.get(routing).attributes('aria-checked')).toBe('false')
    await view.get(routing).trigger('click')
    await button(view, 'common.cancel').trigger('click')
    await createGroup(view)
    expect(view.get(routing).attributes('aria-checked')).toBe('false')
    expect(view.text()).not.toContain('Selected')
  })

  it('keeps the last group selected if another edit is still waiting on a routing account', async () => {
    let resolveAccount!: (account: { id: number; name: string }) => void
    accounts.getById.mockReturnValueOnce(new Promise(resolve => { resolveAccount = resolve }))
    const view = await mountView(
      group({ model_routing_enabled: true, model_routing: { 'initial-*': [3] } }),
      group({ id: 18, name: 'Other', model_routing_enabled: true })
    )
    const [first, second] = view.findAll('button').filter(item => item.text() === 'common.edit')
    await first.trigger('click')
    await second.trigger('click')
    await flushPromises()
    resolveAccount({ id: 3, name: 'Late account' })
    await flushPromises()
    expect(view.get('#edit-group-form').text()).not.toContain('Late account')
    await view.get('#edit-group-form').trigger('submit')
    expect(groups.update).toHaveBeenCalledWith(18, expect.objectContaining({ name: 'Other', model_routing: null }))
    expect(groups.getModelAllowlistCandidates).toHaveBeenLastCalledWith(18, 'anthropic')
  })

  it('shows capacity and wrapping actions in the mobile card and confirms deletion', async () => {
    const matchMedia = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation(query => ({ ...matchMedia(query), matches: false }))
    groups.getCapacitySummary.mockResolvedValue([{
      group_id: 12, concurrency_used: 1, concurrency_max: 8, sessions_used: 2,
      sessions_max: 7, rpm_used: 3, rpm_max: 5
    }])
    const view = await mountView(group({ subscription_type: 'subscription' }))
    expect(view.find('table').exists()).toBe(false)
    expect(view.get('[data-field="capacity"]').text()).toContain('1/8')
    expect(view.get('[data-testid="group-duplicate"]').element.parentElement?.classList.contains('max-md:flex-wrap')).toBe(true)
    await button(view, 'common.delete').trigger('click')
    expect(view.get('[role="dialog"]').text()).toContain('admin.groups.deleteConfirmSubscription')
    expect(groups.delete).not.toHaveBeenCalled()
    await view.get('[role="dialog"] .modal-footer').findAll('button')[1].trigger('click')
    await flushPromises()
    expect(groups.delete).toHaveBeenCalledWith(12)
    expect(groups.list).toHaveBeenCalledTimes(2)
  })

  it('sorts composite routes by priority and id, previews the target and saves the trimmed route', async () => {
    const route = {
      group_id: 12, target_platform: 'openai', upstream_model: '', match_type: 'exact',
      enabled: true, priority: 5, endpoint: 'any', notes: ''
    }
    groups.listCompositeRoutes.mockResolvedValue([
      { ...route, id: 8, public_model: 'later' },
      { ...route, id: 4, public_model: 'first' }
    ])
    groups.previewCompositeRoute.mockResolvedValue({
      matched: true, source: 'route', upstream_model: 'target-model', target_platform: 'openai'
    })
    const view = await mountView(group({ platform: 'composite' }))
    await view.get('[data-testid="group-composite-routes"]').trigger('click')
    await flushPromises()
    const dialog = view.get('[role="dialog"]')
    expect(dialog.get('tbody tr').text()).toContain('first')
    await dialog.findAll('input[type="text"]').at(-1)!.setValue(' preview-me ')
    await dialog.get('[aria-label="admin.groups.compositeRoutes.preview"]').trigger('click')
    await flushPromises()
    expect(groups.previewCompositeRoute).toHaveBeenCalledWith(12, { model: 'preview-me', endpoint: 'any' })
    expect(dialog.text()).toContain('target-model')
    await dialog.get('tbody [title="common.edit"]').trigger('click')
    await dialog.get('form input[required]').setValue(' changed ')
    await dialog.get('form').trigger('submit')
    await flushPromises()
    expect(groups.updateCompositeRoute).toHaveBeenCalledWith(12, 4, {
      public_model: 'changed', match_type: 'exact', target_platform: 'openai', upstream_model: '',
      endpoint: 'any', enabled: true, priority: 5, notes: ''
    })
    expect(groups.listCompositeRoutes).toHaveBeenCalledTimes(2)
  })

  it('loads all groups in saved sort order and persists the reordered drag model before refreshing', async () => {
    const view = await mountView(group())
    const a = group({ id: 1, sort_order: 40 })
    const b = group({ id: 2, sort_order: 10 })
    groups.getAll.mockResolvedValue([a, b])
    await button(view, 'admin.groups.sortOrder').trigger('click')
    await flushPromises()
    const drag = view.getComponent(VueDraggable)
    expect(drag.props('modelValue')).toEqual([b, a])
    drag.vm.$emit('update:modelValue', [a, b])
    await button(view, 'common.save').trigger('click')
    await flushPromises()
    expect(groups.updateSortOrder).toHaveBeenCalledWith([{ id: 1, sort_order: 0 }, { id: 2, sort_order: 10 }])
    expect(groups.list).toHaveBeenCalledTimes(2)
    expect(view.find('[role="dialog"]').exists()).toBe(false)
  })

  it('debounces search, sorts on the server, and cancels the in-flight list when leaving', async () => {
    const view = await mountView(group())
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    const search = view.get('[placeholder="admin.groups.searchGroups"]')
    await search.setValue('old')
    await search.setValue(' new ')
    await vi.advanceTimersByTimeAsync(299)
    expect(groups.list).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(1)
    expect(groups.list.mock.calls[1][2]).toMatchObject({ search: 'new', sort_by: 'sort_order', sort_order: 'asc' })
    groups.list.mockReturnValueOnce(new Promise(() => {}))
    await view.get('th[aria-sort]').trigger('click')
    const [current, , options, request] = groups.list.mock.calls[2]
    expect(current).toBe(1)
    expect(options).toMatchObject({ search: 'new', sort_by: 'name', sort_order: 'asc' })
    expect(request.signal.aborted).toBe(false)
    await search.setValue('unsubmitted')
    view.unmount()
    await vi.advanceTimersByTimeAsync(300)
    expect(request.signal.aborted).toBe(true)
    expect(groups.list).toHaveBeenCalledTimes(3)
  })
})

describe('group update compatibility', () => {
  async function edit(view: View) {
    await button(view, 'common.edit').trigger('click')
    await flushPromises()
    return view.get('#edit-group-form')
  }

  it.each(['pending', 'resolved', 'failed'])('preserves saved and custom choices with %s candidates', async state => {
    const saved = ['old-*', 'keep']
    const view = await mountView(group({ model_allowlist: { enabled: true, models: saved } }))
    let resolve!: (models: string[]) => void
    let reject!: (error: Error) => void
    groups.getModelAllowlistCandidates.mockReturnValueOnce(new Promise<string[]>((done, fail) => {
      resolve = done
      reject = fail
    }))
    const form = await edit(view)
    expect(form.text()).toContain('admin.groups.modelAllowlist.loading')
    const custom = form.get('[placeholder="admin.groups.modelAllowlist.customPlaceholder"]')
    await custom.setValue('custom-*')
    await custom.trigger('keydown.enter')
    if (state === 'resolved') resolve(['keep', 'other', 'custom-*'])
    if (state === 'failed') {
      const log = vi.spyOn(console, 'error').mockImplementation(() => {})
      const failure = new Error('candidates unavailable')
      reject(failure)
      await flushPromises()
      expect(log).toHaveBeenCalledWith(expect.any(String), failure)
    }
    await flushPromises()
    await form.trigger('submit')
    expect(groups.update).toHaveBeenCalledWith(12, expect.objectContaining({
      model_allowlist: { enabled: true, models: ['old-*', 'keep', 'custom-*'] }
    }))
    if (state === 'pending') resolve(['late'])
    await flushPromises()
    expect(groups.update).toHaveBeenCalledTimes(1)
    expect(saved).toEqual(['old-*', 'keep'])
  })

  it('keeps manual deselection and reordering when delayed candidates arrive', async () => {
    const view = await mountView(group({ model_allowlist: { enabled: true, models: ['first', 'second', 'third'] } }))
    let resolve!: (models: string[]) => void
    groups.getModelAllowlistCandidates.mockReturnValueOnce(new Promise<string[]>(done => { resolve = done }))
    const form = await edit(view)
    await form.get('[aria-label="third"]').setValue(false)
    await form.get('.max-h-64.overflow-y-auto').findAll('button')[1].trigger('click')
    resolve(['third', 'first', 'new'])
    await flushPromises()
    expect(form.get<HTMLInputElement>('[aria-label="new"]').element.checked).toBe(false)
    await form.trigger('submit')
    expect(groups.update).toHaveBeenCalledWith(12, expect.objectContaining({
      model_allowlist: { enabled: true, models: ['second', 'first'] }
    }))
  })

  it('sends an empty object when removing the last route and reopens without the old rule', async () => {
    const item = group({ model_routing_enabled: true, model_routing: { 'family-*': [3] } })
    accounts.getById.mockResolvedValue({ id: 3, name: 'Route target' })
    const view = await mountView(item)
    groups.update.mockImplementationOnce(async (_id, payload) => {
      // The update service only assigns model_routing for a non-null map.
      const updated = { ...item, model_routing: payload.model_routing ?? item.model_routing }
      groups.list.mockResolvedValue(page([updated]))
      return updated
    })
    const form = await edit(view)
    const remove = '[title="admin.groups.modelRouting.removeRule"]'
    await form.get(remove).trigger('click')
    await form.trigger('submit')
    await flushPromises()
    const payload = groups.update.mock.calls[0][1]
    expect(payload.model_routing_enabled).toBe(true)
    expect(payload.model_routing).toStrictEqual({})
    const reopened = await edit(view)
    expect(reopened.find(remove).exists()).toBe(false)
    expect(reopened.text()).toContain('admin.groups.modelRouting.addRule')
    expect(accounts.getById).toHaveBeenCalledTimes(1)
  })

  it('retains routing IDs when account names are unavailable and routing is switched off', async () => {
    const routes = { 'family-*': [3, 9] }
    accounts.getById.mockRejectedValue(new Error('unavailable'))
    const view = await mountView(group({ model_routing_enabled: true, model_routing: routes }))
    const form = await edit(view)
    await form.get('[aria-label="admin.groups.modelRouting.title"]').trigger('click')
    await form.trigger('submit')
    expect(groups.update).toHaveBeenCalledWith(12, expect.objectContaining({
      model_routing_enabled: false, model_routing: routes
    }))
  })

  it.each([false, true])('keeps the legacy default when renaming or clearing exact mappings (clear: %s)', async clear => {
    const config = {
      opus_mapped_model: 'family-a', sonnet_mapped_model: 'family-b', haiku_mapped_model: 'family-c',
      exact_model_mappings: { old: 'exact' }
    }
    const view = await mountView(group({
      platform: 'openai', default_mapped_model: 'legacy-model', allow_messages_dispatch: true,
      messages_dispatch_model_config: config, rpm_limit: 42
    }))
    const form = await edit(view)
    await form.get('[data-tour="edit-group-form-name"]').setValue('Renamed')
    if (clear) await form.get('[title="admin.groups.openaiMessages.removeExactMapping"]').trigger('click')
    await form.trigger('submit')
    const payload = groups.update.mock.calls[0][1]
    expect(payload).not.toHaveProperty('default_mapped_model')
    expect(payload).toMatchObject({ name: 'Renamed', rpm_limit: 42 })
    expect(payload.messages_dispatch_model_config).toEqual({
      ...config, exact_model_mappings: clear ? {} : { old: 'exact' }
    })
  })

  it.each(['edit', 'create'])('submits numeric zero when the RPM input is cleared on %s', async mode => {
    const view = await mountView(group({ rpm_limit: 42 }))
    if (mode === 'create') await createGroup(view)
    else await edit(view)
    const input = view.get<HTMLInputElement>('[placeholder="admin.groups.form.rpmLimitPlaceholder"]')
    if (mode === 'create') await input.setValue('42')
    expect(input.element.value).toBe('42')
    await input.setValue('')
    await view.get('[data-tour="group-form-submit"]').trigger('click')
    await flushPromises()
    const payload = mode === 'create' ? groups.create.mock.calls[0][0] : groups.update.mock.calls[0][1]
    expect(payload.rpm_limit).toBe(0)
  })
})
