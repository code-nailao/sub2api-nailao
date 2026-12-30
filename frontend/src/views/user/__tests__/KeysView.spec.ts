import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'

import type { ApiKey, RequestSpeedTier } from '@/types'
import { keysAPI } from '@/api'
import KeysView from '../KeysView.vue'

const {
  listKeys,
  updateKey,
  getPublicSettings,
  getDashboardApiKeysUsage,
  getAvailableGroups,
  getUserGroupRates,
  showError,
  showSuccess,
  copyToClipboard,
  isCurrentStep,
  nextStep,
} = vi.hoisted(() => ({
  listKeys: vi.fn(),
  updateKey: vi.fn(),
  getPublicSettings: vi.fn(),
  getDashboardApiKeysUsage: vi.fn(),
  getAvailableGroups: vi.fn(),
  getUserGroupRates: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  copyToClipboard: vi.fn(),
  isCurrentStep: vi.fn(),
  nextStep: vi.fn(),
}))

const messages: Record<string, string> = {
  'common.actions': 'Actions',
  'common.name': 'Name',
  'common.refresh': 'Refresh',
  'common.status': 'Status',
  'keys.apiKey': 'API Key',
  'keys.allGroups': 'All Groups',
  'keys.allStatus': 'All Status',
  'keys.columnSettings': 'Column Settings',
  'keys.createKey': 'Create API Key',
  'keys.created': 'Created',
  'keys.expiresAt': 'Expires',
  'keys.group': 'Group',
  'keys.id': 'ID',
  'keys.currentConcurrency': 'Current Concurrency',
  'keys.lastUsedAt': 'Last Used',
  'keys.lastUsedIP': 'Last Used IP',
  'keys.rateLimitColumn': 'Rate Limit',
  'keys.searchPlaceholder': 'Search name or key...',
  'keys.status.active': 'Active',
  'keys.status.expired': 'Expired',
  'keys.status.inactive': 'Inactive',
  'keys.status.quota_exhausted': 'Quota exhausted',
  'keys.usage': 'Usage',
}

vi.mock('@/api', () => ({
  keysAPI: {
    list: listKeys,
    create: vi.fn(),
    update: updateKey,
    delete: vi.fn(),
    toggleStatus: vi.fn(),
  },
  authAPI: {
    getPublicSettings,
  },
  usageAPI: {
    getDashboardApiKeysUsage,
  },
  userGroupsAPI: {
    getAvailable: getAvailableGroups,
    getUserGroupRates,
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
  }),
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep,
    nextStep,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const createApiKey = (): ApiKey => ({
  id: 1,
  user_id: 1,
  key: 'sk-test-key',
  name: 'test-key',
  group_id: null,
  status: 'active',
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 0,
  quota_used: 0,
  expires_at: null,
  created_at: '2026-06-27T00:00:00Z',
  updated_at: '2026-06-27T00:00:00Z',
  current_concurrency: 3,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
})

const AppLayoutStub = {
  template: '<div><slot /></div>',
}

const TablePageLayoutStub = {
  template: `
    <div>
      <slot name="filters" />
      <slot name="actions" />
      <slot name="table" />
      <slot name="pagination" />
    </div>
  `,
}

const DataTableStub = {
  name: 'DataTable',
  props: { columns: Array, data: Array, selectedKeys: Array, selectable: Boolean, loading: Boolean },
  emits: ['sort', 'update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map((col) => col.key).join(',') }}</div>
      <div data-test="columns-meta">{{ JSON.stringify(columns.map((col) => ({ key: col.key, sortable: !!col.sortable }))) }}</div>
      <button data-test="sort-current-concurrency" @click="$emit('sort', 'current_concurrency', 'asc')">
        Sort Current Concurrency
      </button>
      <div v-for="row in data" :key="row.id">
        <div
          v-if="columns.some((col) => col.key === 'id')"
          data-test="key-id"
        >
          <slot name="cell-id" :value="row.id" :row="row" />
        </div>
        <slot name="cell-name" :value="row.name" :row="row" />
        <slot name="cell-key" :value="row.key" :row="row" />
        <span data-test="key-status"><slot name="cell-status" :value="row.status" :row="row" /></span>
        <slot name="cell-actions" :row="row" />
        <div data-test="current-concurrency">
          <slot name="cell-current_concurrency" :value="row.current_concurrency" :row="row" />
        </div>
        <div data-test="usage">
          <slot name="cell-usage" :row="row" />
        </div>
        <div
          v-if="columns.some((col) => col.key === 'last_used_ip')"
          data-test="last-used-ip"
        >
          <slot name="cell-last_used_ip" :value="row.last_used_ip" :row="row" />
        </div>
      </div>
      <slot name="empty" />
    </div>
  `,
}

const SelectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue'],
  template: '<select :value="modelValue" @change="$emit(\'update:modelValue\', $event.target.value)"></select>',
}

const SearchInputStub = {
  name: 'SearchInput',
  props: ['modelValue'],
  emits: ['update:modelValue', 'search'],
  template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
}

const PaginationStub = {
  name: 'Pagination',
  props: ['page', 'total', 'pageSize'],
  emits: ['update:page', 'update:pageSize'],
  template: `
    <div>
      <button data-test="page-size-50" @click="$emit('update:pageSize', 50)">50</button>
      <button data-test="page-2" @click="$emit('update:page', 2)">Page 2</button>
    </div>
  `,
}

const IconStub = {
  props: ['name'],
  template: '<span data-test="icon">{{ name }}</span>',
}

const mountView = async ({ realTable = false } = {}) => {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/keys', component: KeysView }],
  })
  await router.push('/keys')
  const wrapper = mount(KeysView, {
    attachTo: realTable ? document.body : undefined,
    global: {
      plugins: [router],
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: realTable ? false : DataTableStub,
        Pagination: PaginationStub,
        BaseDialog: {
          props: ['show', 'title'],
          emits: ['close'],
          template: '<div v-if="show" role="dialog"><button data-test="close-dialog" @click="$emit(\'close\')">Close</button><slot /><slot name="footer" /></div>',
        },
        ConfirmDialog: true,
        EmptyState: true,
        Select: SelectStub,
        SearchInput: SearchInputStub,
        Icon: IconStub,
        UseKeyModal: true,
        BulkEditKeysModal: true,
        EndpointPopover: true,
        GroupBadge: true,
        GroupOptionItem: true,
        Teleport: !realTable,
      },
    },
  })
  await flushPromises()
  await nextTick()
  return wrapper
}

const visibleColumnKeys = (wrapper: VueWrapper) =>
  wrapper.get('[data-test="columns"]').text().split(',').filter(Boolean)

const visibleColumnMeta = (wrapper: VueWrapper): Array<{ key: string; sortable: boolean }> =>
  JSON.parse(wrapper.get('[data-test="columns-meta"]').text())

const getButtonByText = (wrapper: VueWrapper, text: string) => {
  const button = wrapper.findAll('button').find((item) => item.text().includes(text))
  if (!button) {
    throw new Error(`Button not found: ${text}`)
  }
  return button
}

describe('user KeysView column settings', () => {
  beforeEach(() => {
    localStorage.clear()

    listKeys.mockReset()
    updateKey.mockReset()
    vi.mocked(keysAPI.create).mockReset()
    vi.mocked(keysAPI.delete).mockReset()
    vi.mocked(keysAPI.toggleStatus).mockReset()
    getPublicSettings.mockReset()
    getDashboardApiKeysUsage.mockReset()
    getAvailableGroups.mockReset()
    getUserGroupRates.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    copyToClipboard.mockReset()
    isCurrentStep.mockReset()
    nextStep.mockReset()

    listKeys.mockResolvedValue({
      items: [createApiKey()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getPublicSettings.mockResolvedValue({})
    getDashboardApiKeysUsage.mockResolvedValue({ stats: {} })
    getAvailableGroups.mockResolvedValue([])
    getUserGroupRates.mockResolvedValue({})
    isCurrentStep.mockReturnValue(false)
  })

  it('renders a legacy disabled key with the existing inactive label', async () => {
    listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), status: 'disabled' }], total: 1 })
    const wrapper = await mountView()
    expect(wrapper.get('[data-test="key-status"]').text()).toBe('Inactive')
    wrapper.unmount()
  })

  it.each(['available', 'embedded', 'marker'])('shows hub instructions from %s group metadata without exposing the secret', async source => {
    const group = { id: 8, name: 'Shared', request_speed_selection_enabled: true }
    const video = { id: 'fixture-video', enabled: true, verified: true, available: true, capability: 'video' }
    const bound = { ...group, model_hub: { models: [
      video, { ...video, id: 'hidden', enabled: false }, { ...video, id: 'other', capability: 'unknown' },
      { ...video, id: 'unchecked', verified: undefined }, { ...video, id: 'offline', available: false }
    ] } }
    const marker = { ...group, model_hub: { models: [] } }
    const key = { ...createApiKey(), group_id: group.id, group: source === 'embedded' ? bound : marker }
    getAvailableGroups.mockResolvedValue(source === 'available' ? [bound] : [])
    getPublicSettings.mockResolvedValue({ api_base_url: '/gateway/v1/' })
    listKeys.mockResolvedValueOnce({ items: [key], total: 1 })
    const wrapper = await mountView()
    expect(wrapper.text()).not.toContain('keys.importToCcSwitch')
    await getButtonByText(wrapper, 'keys.useKey').trigger('click')
    const guide = wrapper.get('[data-test="key-hub-guide"]')
    expect(guide.text()).toContain('GET /gateway/v1/models')
    expect(guide.text()).toContain('Authorization: Bearer YOUR_API_KEY')
    if (source === 'marker') {
      expect(guide.find('dl').exists()).toBe(false)
      expect(guide.text()).not.toContain('POST')
    } else {
      expect(guide.text()).toContain('POST /v1/videos')
      expect(guide.text()).toContain('GET /v1/videos/lookup')
      expect(guide.get('dd').text()).toBe(video.id)
    }
    expect(guide.text()).not.toContain(key.key)
    expect(wrapper.findComponent({ name: 'UseKeyModal' }).exists()).toBe(false)
    await wrapper.get('[data-test="close-dialog"]').trigger('click')
    expect(wrapper.find('[data-test="key-hub-guide"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('opens the native use-key dialog while keeping key creation and copy', async () => {
    getPublicSettings.mockResolvedValue({ hide_ccs_import_button: false })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'keys.useKey').trigger('click')
    const useKeyModal = wrapper.findComponent({ name: 'UseKeyModal' })
    expect(useKeyModal.props('show')).toBe(true)
    expect(useKeyModal.props('apiKey')).toBe('sk-test-key')
    useKeyModal.vm.$emit('close')
    await nextTick()
    expect(useKeyModal.props('show')).toBe(false)
    expect(getButtonByText(wrapper, 'keys.importToCcSwitch').exists()).toBe(true)
    expect(getButtonByText(wrapper, 'Create API Key').exists()).toBe(true)
    const copyButton = wrapper.find('button[title="keys.copyToClipboard"]')
    expect(copyButton.exists()).toBe(true)
    await copyButton.trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith('sk-test-key', 'keys.copied')
    wrapper.unmount()
  })

  it('uses the upstream CC Switch deeplink and configured public endpoint', async () => {
    getPublicSettings.mockResolvedValue({
      hide_ccs_import_button: false,
      api_base_url: 'https://api.example.test',
      site_name: 'Sources',
    })
    const open = vi.spyOn(window, 'open').mockReturnValue(null)
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'keys.importToCcSwitch').trigger('click')
    expect(open).toHaveBeenCalledTimes(1)
    const [target, browsingContext] = open.mock.calls[0]!
    const url = new URL(String(target))
    expect(url.protocol).toBe('ccswitch:')
    expect(url.hostname).toBe('v1')
    expect(url.pathname).toBe('/import')
    expect(url.searchParams.get('resource')).toBe('provider')
    expect(url.searchParams.get('app')).toBe('claude')
    expect(url.searchParams.get('endpoint')).toBe('https://api.example.test')
    expect(url.searchParams.get('apiKey')).toBe('sk-test-key')
    expect(url.searchParams.get('name')).toBe('Sources')
    expect(browsingContext).toBe('_self')
    wrapper.unmount()
    open.mockRestore()
  })

  it('honors the native hide-CCS setting without hiding use-key', async () => {
    getPublicSettings.mockResolvedValue({ hide_ccs_import_button: true })
    const wrapper = await mountView()
    expect(getButtonByText(wrapper, 'keys.useKey').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('keys.importToCcSwitch')
    wrapper.unmount()
  })

  it.each([
    { platform: 'openai', choice: 'codexHttp', app: 'codex', webSocket: false },
    { platform: 'openai', choice: 'codexWebSocket', app: 'codex', webSocket: true },
    { platform: 'antigravity', choice: 'geminiCli', app: 'gemini', webSocket: undefined },
  ])('imports a $platform key to CC Switch after choosing $choice', async ({ platform, choice, app, webSocket }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Test group', platform } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      const importButton = getButtonByText(wrapper, 'keys.importToCcSwitch')
      await importButton.trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).not.toHaveBeenCalled()

      await importButton.trigger('click')
      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      expect(open).toHaveBeenCalledWith(expect.stringMatching(/^ccswitch:\/\/v1\/import\?/), '_self')
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (webSocket === undefined) {
        expect(params.get('endpoint')).toBe(`${window.location.origin}/antigravity`)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain(`\nsupports_websockets = ${webSocket}\n`)
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
        expect(provider).toContain('experimental_bearer_token = "sk-test-key"')
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { choice: 'claudeCode', app: 'claude' },
    { choice: 'codexHttp', app: 'codex' },
    { choice: 'geminiCli', app: 'gemini' },
  ])('imports a composite key to CC Switch as $app after choosing $choice', async ({ choice, app }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Composite group', platform: 'composite' } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      await getButtonByText(wrapper, 'keys.importToCcSwitch').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      expect(open).not.toHaveBeenCalled()
      const dialogText = wrapper.get('[role="dialog"]').text()
      expect(dialogText).toContain('keys.ccsClientSelect.claudeCode')
      expect(dialogText).toContain('keys.ccsClientSelect.codexHttp')
      expect(dialogText).toContain('keys.ccsClientSelect.geminiCli')
      expect(dialogText).not.toContain('keys.ccsClientSelect.codexWebSocket')

      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (app === 'claude' || app === 'gemini') {
        expect(params.get('endpoint')).toBe(window.location.origin)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain('\nsupports_websockets = false\n')
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { initialStatus: 'quota_exhausted', status: 'active', formStatus: 'active' },
    { initialStatus: 'inactive', status: 'inactive', formStatus: 'inactive' },
    { initialStatus: 'active', status: 'active', formStatus: 'inactive' },
  ] as const)('syncs quota reset from $initialStatus to $status with form status $formStatus', async ({ initialStatus, status, formStatus }) => {
    const key: ApiKey = {
      ...createApiKey(), group_id: 1, quota: 10, quota_used: 10,
      status: initialStatus,
    }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, status, quota_used: 0 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'common.edit').trigger('click')
    await wrapper.get('[data-tour="key-form-name"]').setValue('Unsaved name')
    const statusSelect = wrapper.findAllComponents({ name: 'Select' })
      .find((select) => select.props('options').length === 2 &&
        select.props('options')[0].value === 'active')!
    statusSelect.vm.$emit('update:modelValue', 'inactive')
    await wrapper.get('button[title="keys.resetQuotaUsed"]').trigger('click')
    const confirmation = wrapper.findAllComponents({ name: 'ConfirmDialog' })
      .find((dialog) => dialog.props('title') === 'keys.resetQuotaTitle')!
    confirmation.vm.$emit('confirm')
    await flushPromises()

    expect(updateKey).toHaveBeenNthCalledWith(1, key.id, { reset_quota: true })
    expect(wrapper.findComponent({ name: 'DataTable' }).props('data')[0])
      .toMatchObject({ status, quota_used: 0 })
    expect(statusSelect.props('modelValue')).toBe(formStatus)
    expect((wrapper.get('[data-tour="key-form-name"]').element as HTMLInputElement).value)
      .toBe('Unsaved name')

    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenNthCalledWith(2, key.id, expect.objectContaining({ name: 'Unsaved name', status: formStatus }))
    wrapper.unmount()
  })

  it('uses the default API key columns with low-frequency columns hidden', async () => {
    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'group',
      'current_concurrency',
      'usage',
      'expires_at',
      'status',
      'created_at',
      'actions',
    ])
    expect(visibleColumnKeys(wrapper)).not.toContain('rate_limit')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_at')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_ip')
    expect(visibleColumnKeys(wrapper)).not.toContain('id')
  })

  it('opens bulk editing with only selected visible keys', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    expect(table.props('selectable')).toBe(true)
    table.vm.$emit('update:selectedKeys', [1, 99])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    const modal = wrapper.findComponent({ name: 'BulkEditKeysModal' })
    expect(modal.props('show')).toBe(true)
    expect(modal.props('selectedKeys').map((key: ApiKey) => key.id)).toEqual([1])
    wrapper.unmount()
  })

  it.each(['filter', 'page size', 'sort'])('clears selection on %s changes', async (change) => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    if (change === 'filter') {
      wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    } else if (change === 'page size') {
      await wrapper.get('[data-test="page-size-50"]').trigger('click')
    } else {
      table.vm.$emit('sort', 'created_at', 'asc')
    }
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    expect(wrapper.find('[data-test="bulk-edit-keys"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('removes successful keys from the selection and refreshes the table', async () => {
    listKeys.mockResolvedValue({
      items: [createApiKey(), { ...createApiKey(), id: 2, name: 'Second' }],
      total: 2, pages: 1
    })
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1, 2])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    wrapper.findComponent({ name: 'BulkEditKeysModal' }).vm.$emit('updated', [1])
    await flushPromises()
    expect(listKeys).toHaveBeenCalledTimes(2)
    expect(table.props('selectedKeys')).toEqual([2])
    wrapper.unmount()
  })

  it('drops keys that are no longer visible after a refresh', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    listKeys.mockResolvedValue({ items: [], total: 0, pages: 0 })
    await wrapper.get('button[title="Refresh"]').trigger('click')
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    wrapper.unmount()
  })

  it('shows a hidden column when toggled and persists the preference', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Rate Limit').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('rate_limit')
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['id', 'last_used_at', 'last_used_ip'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('shows the API key ID column when toggled', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'ID').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('id')
    expect(wrapper.get('[data-test="key-id"]').text()).toBe('#1')
    expect(visibleColumnMeta(wrapper).find((column) => column.key === 'id')?.sortable).toBe(true)
  })

  it('shows the last used IP column when toggled', async () => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), last_used_ip: '203.0.113.10' }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Last Used IP').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('last_used_ip')
    expect(wrapper.get('[data-test="last-used-ip"]').text()).toBe('203.0.113.10')
  })

  it('restores column preferences from localStorage on mount', async () => {
    localStorage.setItem('api-key-hidden-columns', JSON.stringify(['group', 'created_at']))
    localStorage.setItem('api-key-column-settings-version', '1')

    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'current_concurrency',
      'usage',
      'rate_limit',
      'expires_at',
      'status',
      'last_used_at',
      'actions',
    ])
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['group', 'created_at', 'last_used_ip', 'id'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('does not include always-visible columns in the toggleable menu', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await nextTick()

    const columnMenuText = wrapper.text()
    expect(columnMenuText).toContain('API Key')
    expect(columnMenuText).toContain('ID')
    expect(columnMenuText).toContain('Current Concurrency')
    expect(columnMenuText).toContain('Rate Limit')
    expect(columnMenuText).toContain('Last Used IP')
    expect(columnMenuText).not.toContain('Name')
    expect(columnMenuText).not.toContain('Actions')
  })

  it('renders the current concurrency value', async () => {
    const wrapper = await mountView()

    expect(wrapper.get('[data-test="current-concurrency"]').text()).toBe('3')
  })

  it('marks current concurrency as sortable', async () => {
    const wrapper = await mountView()

    const currentConcurrencyColumn = visibleColumnMeta(wrapper).find(
      (column) => column.key === 'current_concurrency'
    )
    expect(currentConcurrencyColumn?.sortable).toBe(true)
  })

  it.each([
    { key: 'current_concurrency', order: 'asc' },
    { key: 'group', order: 'asc' },
    { key: 'group', order: 'desc' },
  ] as const)('keeps filters and resets pagination and selection when sorting $key $order', async ({ key, order }) => {
    getAvailableGroups.mockResolvedValue([{ id: 42, name: 'OpenAI' }])
    const wrapper = await mountView()

    await wrapper.get('[data-test="page-size-50"]').trigger('click')
    await flushPromises()

    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('update:modelValue', 'target')
    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    await flushPromises()

    const selects = wrapper.findAllComponents({ name: 'Select' })
    await selects[0].vm.$emit('update:modelValue', 42)
    await flushPromises()
    await selects[1].vm.$emit('update:modelValue', 'active')
    await flushPromises()

    await wrapper.get('[data-test="page-2"]').trigger('click')
    await flushPromises()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    expect(table.props('selectedKeys')).toEqual([1])
    expect(visibleColumnMeta(wrapper).find((column) => column.key === key)?.sortable).toBe(true)
    listKeys.mockClear()

    table.vm.$emit('sort', key, order)
    await flushPromises()

    expect(table.props('selectedKeys')).toEqual([])
    expect(listKeys).toHaveBeenLastCalledWith(
      1,
      50,
      {
        search: 'target',
        status: 'active',
        group_id: 42,
        sort_by: key,
        sort_order: order,
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  describe('create provider selection', () => {
    const platforms = ['anthropic', 'openai', 'kimi', 'zhipu', 'deepseek', 'minimax', 'gemini', 'grok', 'antigravity', 'composite', 'opencode_go', 'typesafe']
    const availableGroups = platforms.map((platform, index) => ({
      id: index + 1,
      // Deliberately ambiguous names: classification must follow the platform.
      name: `Shared group ${index + 1}`,
      platform,
      rate_multiplier: 1,
      subscription_type: 'standard',
    }))
    const groupSelect = (wrapper: VueWrapper) => wrapper.findComponent('[data-tour="key-form-group"]')
    const optionIds = (wrapper: VueWrapper) => groupSelect(wrapper).props('options').map((option: { value: number }) => option.value)
    const chooseProvider = (wrapper: VueWrapper, value: string) => wrapper.get(`input[name="key-provider"][value="${value}"]`).setValue()
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      return wrapper
    }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue(availableGroups)
    })

    it('returns to the refreshed list with a single success toast and no follow-up dialog', async () => {
      const wrapper = await openCreate()
      const created = { ...createApiKey(), id: 99, name: 'Example', key: 'example-created-for-test', group_id: 1 }
      vi.mocked(keysAPI.create).mockResolvedValueOnce(created)
      listKeys.mockClear()
      listKeys.mockResolvedValueOnce({
        items: [{ ...created, group: availableGroups[0] }], total: 1, page: 1, page_size: 20, pages: 1,
      })
      await wrapper.get('[data-tour="key-form-name"]').setValue(created.name)
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()

      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(showSuccess).toHaveBeenCalledOnce()
      expect(showSuccess).toHaveBeenCalledWith('keys.keyCreatedSuccess')
      expect(nextStep).not.toHaveBeenCalled()
      expect(listKeys).toHaveBeenCalledOnce()
      expect(wrapper.text()).toContain(created.name)
      expect(wrapper.text()).not.toContain(created.key)
      const setup = wrapper.findComponent({ name: 'UseKeyModal' })
      expect(setup.props('show')).toBe(false)
      expect(copyToClipboard).not.toHaveBeenCalled()

      await wrapper.get('button[title="keys.copyToClipboard"]').trigger('click')
      expect(copyToClipboard).toHaveBeenCalledWith(created.key, 'keys.copied')
      await getButtonByText(wrapper, 'keys.useKey').trigger('click')
      expect(setup.props()).toMatchObject({ show: true, apiKey: created.key, platform: 'anthropic' })
      expect(keysAPI.create).toHaveBeenCalledOnce()
      setup.vm.$emit('close')
      await nextTick()
      expect(setup.props('apiKey')).toBe('')
      wrapper.unmount()
    })

    it('keeps the draft on failure and advances the submit tour only after a successful retry', async () => {
      const wrapper = await openCreate()
      isCurrentStep.mockReturnValue(true)
      listKeys.mockClear()
      vi.mocked(keysAPI.create)
        .mockRejectedValueOnce({ response: { data: { detail: 'Name already taken' } } })
        .mockResolvedValueOnce(createApiKey())
      await wrapper.get('[data-tour="key-form-name"]').setValue('Example')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()

      expect(showError).toHaveBeenCalledWith('Name already taken')
      expect(showSuccess).not.toHaveBeenCalled()
      expect(nextStep).not.toHaveBeenCalled()
      expect(listKeys).not.toHaveBeenCalled()
      expect(wrapper.get<HTMLInputElement>('[data-tour="key-form-name"]').element.value).toBe('Example')
      expect(groupSelect(wrapper).props('modelValue')).toBe(1)
      expect(wrapper.get<HTMLButtonElement>('[data-tour="key-form-submit"]').element.disabled).toBe(false)

      await wrapper.get('[data-tour="key-form-name"]').setValue('Updated')
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(isCurrentStep).toHaveBeenCalledWith('[data-tour="key-form-submit"]')
      expect(nextStep).toHaveBeenCalledOnce()
      expect(nextStep).toHaveBeenCalledWith(500)
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      wrapper.unmount()
    })

    it('classifies all configured platforms and retains the complete table filter', async () => {
      const wrapper = await openCreate()
      expect(wrapper.findAll('input[name="key-provider"]')).toHaveLength(4)
      expect(optionIds(wrapper)).toEqual([1])
      await chooseProvider(wrapper, 'openai')
      expect(optionIds(wrapper)).toEqual([2])
      await chooseProvider(wrapper, 'domestic')
      expect(optionIds(wrapper)).toEqual([3, 4, 5, 6])
      await chooseProvider(wrapper, 'other')
      expect(optionIds(wrapper)).toEqual([7, 8, 9, 10, 11, 12])
      expect(wrapper.findAllComponents({ name: 'Select' })[0].props('options')).toHaveLength(14)
    })

    it('clears the previous group on provider change and submits only the newly selected group', async () => {
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('My key')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      await chooseProvider(wrapper, 'domestic')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('keys.groupRequired')

      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      vi.mocked(keysAPI.create).mockResolvedValue({ ...createApiKey(), group_id: 5 })
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0].slice(0, 2)).toEqual(['My key', 5])
    })

    it('defaults to a provider with available groups and disables empty categories', async () => {
      getAvailableGroups.mockResolvedValue([availableGroups[5]])
      const wrapper = await openCreate()
      expect(wrapper.get<HTMLInputElement>('input[value="domestic"]').element.checked).toBe(true)
      expect(wrapper.get<HTMLInputElement>('input[value="anthropic"]').element.disabled).toBe(true)
      expect(optionIds(wrapper)).toEqual([6])
    })

    it('shows the empty state when no groups are available', async () => {
      getAvailableGroups.mockResolvedValue([])
      const wrapper = await openCreate()
      expect(wrapper.get('[data-tour="key-form-provider"]').text()).toContain('common.noGroupsAvailable')
      expect(optionIds(wrapper)).toEqual([])
      expect(wrapper.findAll<HTMLInputElement>('input[name="key-provider"]').every((input) => input.element.disabled)).toBe(true)
    })

    it('selects an available provider when groups arrive after opening', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const wrapper = await openCreate()
      resolveGroups([availableGroups[1]])
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('input[value="openai"]').element.checked).toBe(true)
      expect(optionIds(wrapper)).toEqual([2])
    })

    it('resets provider and group when reopening create, and preserves edit options', async () => {
      const wrapper = await openCreate()
      await chooseProvider(wrapper, 'domestic')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      expect(optionIds(wrapper)).toEqual([1])
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.find('[data-tour="key-form-provider"]').exists()).toBe(false)
      expect(optionIds(wrapper)).toHaveLength(12)
    })
  })

  describe('recommended group scope', () => {
    const scopeGroups = [
      { id: 1, platform: 'anthropic' },
      { id: 2, platform: 'openai' },
      { id: 3, platform: 'kimi' },
      { id: 4, platform: 'deepseek' },
      { id: 5, platform: 'gemini' },
    ].map((group) => ({ ...group, name: `Neutral group ${group.id}`, rate_multiplier: 1, subscription_type: 'standard' }))
    const groupSelect = (wrapper: VueWrapper) => wrapper.findComponent('[data-tour="key-form-group"]')
    const optionIds = (wrapper: VueWrapper) => groupSelect(wrapper).props('options').map((option: { value: number }) => option.value)
    const providerDisabled = (wrapper: VueWrapper, value: string) => wrapper.get<HTMLInputElement>(`input[name="key-provider"][value="${value}"]`).element.disabled
    const chooseProvider = (wrapper: VueWrapper, value: string) => wrapper.get(`input[name="key-provider"][value="${value}"]`).setValue()
    const scopeButton = (wrapper: VueWrapper, scope: string) => wrapper.get(`[data-test="key-group-scope-${scope}"]`)
    const openCreate = async (settings: Record<string, unknown> = {}) => {
      getPublicSettings.mockResolvedValue(settings)
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      return wrapper
    }
    const recommendedSettings = { key_recommended_group_ids: [2, 4, 99], key_recommended_label: 'Starter picks' }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue(scopeGroups)
    })

    it('shows no toggle and the full list when nothing is recommended', async () => {
      const wrapper = await openCreate({})
      expect(wrapper.find('[data-test="key-group-scope"]').exists()).toBe(false)
      expect(providerDisabled(wrapper, 'anthropic')).toBe(false)
      expect(optionIds(wrapper)).toEqual([1])
      await chooseProvider(wrapper, 'other')
      expect(optionIds(wrapper)).toEqual([5])
    })

    it('shows all available groups despite a saved preference when public recommendation IDs are empty', async () => {
      localStorage.setItem('keys.createGroupScope', 'recommended')
      const wrapper = await openCreate({ ...recommendedSettings, key_recommended_group_ids: [] })
      expect(wrapper.find('[data-test="key-group-scope"]').exists()).toBe(false)
      const ids: number[] = []
      for (const provider of wrapper.findAll<HTMLInputElement>('input[name="key-provider"]')) {
        expect(provider.element.disabled).toBe(false)
        await provider.setValue()
        ids.push(...optionIds(wrapper))
      }
      expect(ids.sort((a, b) => a - b)).toEqual(scopeGroups.map(group => group.id))
    })

    it('defaults to the recommended scope and narrows providers and groups', async () => {
      const wrapper = await openCreate(recommendedSettings)
      expect(scopeButton(wrapper, 'recommended').text()).toBe('Starter picks')
      expect(scopeButton(wrapper, 'all').text()).toBe('keys.groupScope.all')
      expect(scopeButton(wrapper, 'recommended').attributes('aria-pressed')).toBe('true')
      expect(providerDisabled(wrapper, 'anthropic')).toBe(true)
      expect(providerDisabled(wrapper, 'openai')).toBe(false)
      expect(providerDisabled(wrapper, 'domestic')).toBe(false)
      expect(providerDisabled(wrapper, 'other')).toBe(true)
      expect(optionIds(wrapper)).toEqual([2])
      await chooseProvider(wrapper, 'domestic')
      expect(optionIds(wrapper)).toEqual([4])
    })

    it('falls back to the built-in label when the admin label is empty', async () => {
      const wrapper = await openCreate({ key_recommended_group_ids: [2], key_recommended_label: '' })
      expect(scopeButton(wrapper, 'recommended').text()).toBe('keys.groupScope.recommendedDefault')
    })

    it('restores the full list on all groups and remembers the choice after a reload', async () => {
      const wrapper = await openCreate(recommendedSettings)
      await scopeButton(wrapper, 'all').trigger('click')
      expect(scopeButton(wrapper, 'all').attributes('aria-pressed')).toBe('true')
      expect(providerDisabled(wrapper, 'anthropic')).toBe(false)
      expect(providerDisabled(wrapper, 'other')).toBe(false)
      await chooseProvider(wrapper, 'anthropic')
      expect(optionIds(wrapper)).toEqual([1])
      expect(localStorage.getItem('keys.createGroupScope')).toBe('all')
      wrapper.unmount()

      const reopened = await openCreate(recommendedSettings)
      expect(scopeButton(reopened, 'all').attributes('aria-pressed')).toBe('true')
      expect(optionIds(reopened)).toEqual([1])
    })

    it('starts on all groups when that was stored earlier', async () => {
      localStorage.setItem('keys.createGroupScope', 'all')
      const wrapper = await openCreate(recommendedSettings)
      expect(scopeButton(wrapper, 'all').attributes('aria-pressed')).toBe('true')
      expect(providerDisabled(wrapper, 'anthropic')).toBe(false)
    })

    it('ignores configured IDs the user cannot use and hides the toggle when none remain', async () => {
      const wrapper = await openCreate({ key_recommended_group_ids: [98, 99], key_recommended_label: 'Starter picks' })
      expect(wrapper.find('[data-test="key-group-scope"]').exists()).toBe(false)
      expect(providerDisabled(wrapper, 'anthropic')).toBe(false)
      expect(optionIds(wrapper)).toEqual([1])
    })

    it('clears a selected group that falls outside the new scope', async () => {
      const wrapper = await openCreate({ key_recommended_group_ids: [2], key_recommended_label: '' })
      await scopeButton(wrapper, 'all').trigger('click')
      await chooseProvider(wrapper, 'anthropic')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      expect(groupSelect(wrapper).props('modelValue')).toBe(1)
      await scopeButton(wrapper, 'recommended').trigger('click')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      expect(optionIds(wrapper)).toEqual([2])
    })

    it('leaves the edit dialog and the list group filter on all groups', async () => {
      getPublicSettings.mockResolvedValue({ key_recommended_group_ids: [2], key_recommended_label: '' })
      const wrapper = await mountView()
      expect(wrapper.findAllComponents({ name: 'Select' })[0].props('options')).toHaveLength(scopeGroups.length + 2)
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.find('[data-test="key-group-scope"]').exists()).toBe(false)
      expect(wrapper.find('[data-tour="key-form-provider"]').exists()).toBe(false)
      expect(optionIds(wrapper)).toHaveLength(scopeGroups.length)
    })
  })

  describe('DeepSeek Key tool injection', () => {
    const deepSeekGroup = {
      id: 42, name: 'DeepSeek', platform: 'deepseek', subscription_type: 'standard',
      deepseek_tools: { enabled: true, auto_inject: true },
    }
    const otherGroup = { id: 43, name: 'Kimi', platform: 'kimi', subscription_type: 'standard' }
    const selectGroup = async (wrapper: VueWrapper, id: number) => {
      wrapper.findComponent('[data-tour="key-form-group"]').vm.$emit('update:modelValue', id)
      await nextTick()
    }
    const switchSelector = '[role="switch"][aria-labelledby="key-form-deepseek-tool-injection-label"]'
    const injectionSwitch = (wrapper: VueWrapper) => wrapper.get(switchSelector)
    const seedKey = (overrides: Partial<ApiKey>) => {
      const key = { ...createApiKey(), group_id: deepSeekGroup.id, ...overrides }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      updateKey.mockResolvedValue(key)
    }
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await wrapper.get('[data-tour="key-form-name"]').setValue('New project key')
      return wrapper
    }
    const submit = async (wrapper: VueWrapper) => {
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
    }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue([deepSeekGroup, otherGroup])
      vi.mocked(keysAPI.create).mockResolvedValue(createApiKey())
    })

    it('follows the group by default and keeps DeepSeek injection in collapsed more settings', async () => {
      const wrapper = await openCreate()
      expect(wrapper.find(switchSelector).exists()).toBe(false)
      await selectGroup(wrapper, deepSeekGroup.id)
      expect(wrapper.get('[data-test="key-more-settings-toggle"]').attributes('aria-expanded')).toBe('false')
      expect(wrapper.get<HTMLElement>('#key-more-settings-panel').element.style.display).toBe('none')
      await wrapper.get('[data-test="key-more-settings-toggle"]').trigger('click')
      expect(wrapper.get<HTMLElement>('#key-more-settings-panel').element.style.display).toBe('')
      expect(injectionSwitch(wrapper).attributes('aria-checked')).toBe('true')
      await submit(wrapper)
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0][8]).toBe('inherit')
      wrapper.unmount()
    })

    it('shows inherited injection off when the group tools are disabled or automatic injection is off', async () => {
      const disabledTools = { ...deepSeekGroup, deepseek_tools: { enabled: false, auto_inject: true } }
      const manualTools = { ...deepSeekGroup, id: 43, deepseek_tools: { enabled: true, auto_inject: false } }
      getAvailableGroups.mockResolvedValue([disabledTools, manualTools, { ...deepSeekGroup, id: 44 }])
      const wrapper = await openCreate()
      await selectGroup(wrapper, 42)
      expect(injectionSwitch(wrapper).attributes('aria-checked')).toBe('false')
      await selectGroup(wrapper, 43)
      expect(injectionSwitch(wrapper).attributes('aria-checked')).toBe('false')
      await selectGroup(wrapper, 44)
      expect(injectionSwitch(wrapper).attributes('aria-checked')).toBe('true')
      wrapper.unmount()
    })

    it('locks injection off when the group disables tools without changing the saved Key override', async () => {
      seedKey({ deepseek_tool_mode: 'enabled' })
      getAvailableGroups.mockResolvedValue([{
        ...deepSeekGroup,
        deepseek_tools: { enabled: false, auto_inject: true },
      }])
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(injectionSwitch(wrapper).attributes('aria-checked')).toBe('false')
      expect(injectionSwitch(wrapper).attributes('disabled')).toBeDefined()
      expect(wrapper.get('#key-form-deepseek-tool-injection-hint').text()).toBe('deepseekTools.keyGroupDisabled')
      wrapper.getComponent({ name: 'Toggle' }).vm.$emit('update:modelValue', false)
      await wrapper.get('[data-tour="key-form-name"]').setValue('Renamed key')
      await submit(wrapper)
      expect(updateKey).toHaveBeenCalledOnce()
      expect(updateKey.mock.calls[0][1]).toMatchObject({ name: 'Renamed key' })
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('deepseek_tool_mode')
      wrapper.unmount()
    })

    it('hides and omits the mode when switching to another platform before creating', async () => {
      const wrapper = await openCreate()
      await selectGroup(wrapper, deepSeekGroup.id)
      await wrapper.get('[data-test="key-more-settings-toggle"]').trigger('click')
      await injectionSwitch(wrapper).trigger('click')
      await selectGroup(wrapper, otherGroup.id)
      expect(wrapper.find(switchSelector).exists()).toBe(false)
      await submit(wrapper)
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0][1]).toBe(otherGroup.id)
      expect(vi.mocked(keysAPI.create).mock.calls[0][8]).toBeUndefined()
      wrapper.unmount()
    })

    it.each([[undefined, true], ['inherit', true], ['enabled', true], ['disabled', false]] as const)(
      'displays and preserves the existing %s mode when only the name changes', async (existingMode, checked) => {
        seedKey({ deepseek_tool_mode: existingMode })
        const wrapper = await mountView()
        await getButtonByText(wrapper, 'common.edit').trigger('click')
        expect(injectionSwitch(wrapper).attributes('aria-checked')).toBe(String(checked))
        await wrapper.get('[data-tour="key-form-name"]').setValue('Renamed key')
        await submit(wrapper)
        expect(updateKey).toHaveBeenCalledOnce()
        expect(updateKey.mock.calls[0][1]).toMatchObject({ name: 'Renamed key' })
        expect(updateKey.mock.calls[0][1]).not.toHaveProperty('deepseek_tool_mode')
        wrapper.unmount()
      },
    )

    it.each([['inherit', 'disabled'], ['disabled', 'enabled']] as const)(
      'changes %s to %s on toggle', async (existingMode, newMode) => {
        seedKey({ deepseek_tool_mode: existingMode })
        const wrapper = await mountView()
        await getButtonByText(wrapper, 'common.edit').trigger('click')
        const disclosure = wrapper.get('[data-test="key-more-settings-toggle"]')
        if (disclosure.attributes('aria-expanded') === 'false') await disclosure.trigger('click')
        await injectionSwitch(wrapper).trigger('click')
        expect(injectionSwitch(wrapper).attributes('aria-checked')).toBe(String(newMode === 'enabled'))
        await submit(wrapper)
        expect(updateKey).toHaveBeenCalledOnce()
        expect(updateKey.mock.calls[0][1]).toMatchObject({ deepseek_tool_mode: newMode })
        wrapper.unmount()
      },
    )
  })

  describe('Key more settings and Anthropic cache TTL', () => {
    const anthropicGroup = { id: 42, name: 'Anthropic', platform: 'anthropic', subscription_type: 'standard' }
    const ordinaryGroup = { id: 43, name: 'Anthropic by name only', platform: 'openai', subscription_type: 'standard' }
    const disclosure = (wrapper: VueWrapper) => wrapper.get('[data-test="key-more-settings-toggle"]')
    const ttl = '#key-form-anthropic-cache-ttl'
    const selectTtl = async (wrapper: VueWrapper, value: string) => {
      wrapper.getComponent(ttl).vm.$emit('update:modelValue', value)
      await nextTick()
    }
    const selectGroup = async (wrapper: VueWrapper, id: number) => {
      wrapper.findComponent('[data-tour="key-form-group"]').vm.$emit('update:modelValue', id)
      await nextTick()
    }
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await wrapper.get('[data-tour="key-form-name"]').setValue('Project key')
      return wrapper
    }
    const openEdit = async (groupId: number) => {
      const key: ApiKey = { ...createApiKey(), group_id: groupId, anthropic_cache_ttl_mode: '1h' }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      updateKey.mockResolvedValue(key)
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      return wrapper
    }
    const submit = async (wrapper: VueWrapper) => {
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
    }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue([anthropicGroup, ordinaryGroup])
      vi.mocked(keysAPI.create).mockResolvedValue(createApiKey())
    })

    it('keeps advanced fields collapsed and retains the chosen TTL on reopening', async () => {
      const wrapper = await openCreate()
      await selectGroup(wrapper, anthropicGroup.id)
      expect(disclosure(wrapper).attributes('aria-expanded')).toBe('false')
      const panel = wrapper.get<HTMLElement>('#key-more-settings-panel')
      expect(panel.element.style.display).toBe('none')
      await disclosure(wrapper).trigger('click')
      expect(panel.element.style.display).toBe('')
      const selector = wrapper.getComponent(ttl)
      expect(selector.props('modelValue')).toBe('inherit')
      expect(selector.props('options').map((option: { value: string }) => option.value)).toEqual(['inherit', 'off', '5m', '1h'])
      await selectTtl(wrapper, '5m')
      await disclosure(wrapper).trigger('click')
      await disclosure(wrapper).trigger('click')
      expect(selector.props('modelValue')).toBe('5m')
      await submit(wrapper)
      expect(vi.mocked(keysAPI.create).mock.calls[0][10]).toBe('5m')
      wrapper.unmount()
    })

    it('omits the draft TTL when the selected group is not Anthropic', async () => {
      const wrapper = await openCreate()
      await selectGroup(wrapper, anthropicGroup.id)
      await disclosure(wrapper).trigger('click')
      await selectTtl(wrapper, 'off')
      await wrapper.get('[data-tour="key-form-provider"] input[value="openai"]').setValue()
      await selectGroup(wrapper, ordinaryGroup.id)
      expect(wrapper.find(ttl).exists()).toBe(false)
      await submit(wrapper)
      expect(vi.mocked(keysAPI.create).mock.calls[0][1]).toBe(ordinaryGroup.id)
      expect(vi.mocked(keysAPI.create).mock.calls[0][10]).toBeUndefined()
      wrapper.unmount()
    })

    it('opens advanced settings for a saved TTL and can follow global settings explicitly', async () => {
      const wrapper = await openEdit(anthropicGroup.id)
      expect(disclosure(wrapper).attributes('aria-expanded')).toBe('true')
      expect(wrapper.getComponent(ttl).props('modelValue')).toBe('1h')
      await selectTtl(wrapper, 'inherit')
      await submit(wrapper)
      expect(updateKey.mock.calls[0][1]).toMatchObject({ anthropic_cache_ttl_mode: 'inherit' })
      wrapper.unmount()
    })

    it('inherits by default for a new Anthropic Key and resets the next draft to inherit', async () => {
      const wrapper = await openCreate()
      await selectGroup(wrapper, anthropicGroup.id)
      await submit(wrapper)
      expect(vi.mocked(keysAPI.create).mock.calls[0][10]).toBe('inherit')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await selectGroup(wrapper, anthropicGroup.id)
      await selectTtl(wrapper, '1h')
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await selectGroup(wrapper, anthropicGroup.id)
      expect(wrapper.getComponent(ttl).props('modelValue')).toBe('inherit')
      wrapper.unmount()
    })

    it('preserves an existing inherited TTL when saving unrelated Key settings', async () => {
      const key: ApiKey = { ...createApiKey(), group_id: anthropicGroup.id, anthropic_cache_ttl_mode: 'inherit' }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      updateKey.mockResolvedValue(key)
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.getComponent(ttl).props('modelValue')).toBe('inherit')
      await submit(wrapper)
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('anthropic_cache_ttl_mode')
      wrapper.unmount()
    })

    it('leaves a stored TTL untouched when editing a non-Anthropic Key', async () => {
      const wrapper = await openEdit(ordinaryGroup.id)
      expect(disclosure(wrapper).attributes('aria-expanded')).toBe('false')
      await disclosure(wrapper).trigger('click')
      expect(wrapper.find(ttl).exists()).toBe(false)
      await submit(wrapper)
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('anthropic_cache_ttl_mode')
      wrapper.unmount()
    })

    it('reopens more settings to show a custom-Key validation error with the draft intact', async () => {
      const wrapper = await openCreate()
      await selectGroup(wrapper, anthropicGroup.id)
      await disclosure(wrapper).trigger('click')
      await wrapper.get('[role="switch"][aria-labelledby="key-form-custom-key-label"]').trigger('click')
      const input = wrapper.get<HTMLInputElement>('input[aria-labelledby="key-form-custom-key-label"]')
      const scroll = vi.fn()
      Object.defineProperty(input.element, 'scrollIntoView', { value: scroll })
      await input.setValue('too-short')
      await disclosure(wrapper).trigger('click')
      await submit(wrapper)
      expect(disclosure(wrapper).attributes('aria-expanded')).toBe('true')
      expect(input.element.value).toBe('too-short')
      expect(scroll).toHaveBeenCalledWith(expect.objectContaining({ block: 'center' }))
      expect(input.attributes('aria-invalid')).toBe('true')
      expect(wrapper.get('#key-form-custom-key-description').text()).toBe('keys.customKeyTooShort')
      expect(keysAPI.create).not.toHaveBeenCalled()
      wrapper.unmount()
    })
  })

  describe('native per-Key request tiers', () => {
    const speedGroup = (overrides: Record<string, unknown> = {}) => ({
      id: 42,
      name: 'Speed-enabled group',
      platform: 'openai',
      rate_multiplier: 0.15,
      subscription_type: 'standard',
      request_speed_selection_enabled: true,
      default_request_speed_tier: 'ultrafast' as RequestSpeedTier,
      available_request_speed_tiers: ['fast', 'ultrafast'] as RequestSpeedTier[],
      ...overrides,
    })
    const ordinaryGroup = {
      id: 43,
      name: 'Ordinary group',
      platform: 'openai',
      rate_multiplier: 0.1,
      subscription_type: 'standard',
      request_speed_selection_enabled: false,
    }
    const selectFormGroup = async (wrapper: VueWrapper, id: number) => {
      wrapper.findComponent('[data-tour="key-form-group"]').vm.$emit('update:modelValue', id)
      await nextTick()
    }
    const seedKey = (overrides: Partial<ApiKey> = {}) => {
      const key = { ...createApiKey(), group_id: 42, ...overrides }
      listKeys.mockResolvedValue({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
      updateKey.mockResolvedValue(key)
      return key
    }
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await wrapper.get('[data-tour="key-form-name"]').setValue('New speed key')
      await selectFormGroup(wrapper, 42)
      return wrapper
    }
    const radio = (wrapper: VueWrapper, value: RequestSpeedTier) =>
      wrapper.get<HTMLInputElement>(`input[name="request-speed"][value="${value}"]`)

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue([speedGroup(), ordinaryGroup])
      vi.mocked(keysAPI.create).mockResolvedValue({ ...createApiKey(), group_id: 42 })
    })

    it('keeps the tier in the enabled Key name and adds no table column', async () => {
      listKeys.mockResolvedValue({ items: [
        { ...createApiKey(), id: 1, group_id: 42, request_speed_tier: 'fast' },
        { ...createApiKey(), id: 2, group_id: 42, request_speed_tier: null },
        // An unrelated group cannot expose a stale explicit tier.
        { ...createApiKey(), id: 3, group_id: 43, request_speed_tier: 'fast' },
      ], total: 3, page: 1, page_size: 20, pages: 1 })
      const wrapper = await mountView()
      const badges = wrapper.findAll('[data-testid="key-request-speed-badge"]')
      expect(badges).toHaveLength(2)
      expect(badges[0].text()).toContain('Fast')
      expect(badges[1].text()).toContain('Ultrafast')
      expect(badges.every(badge => badge.classes().includes('whitespace-nowrap'))).toBe(true)
      expect(visibleColumnKeys(wrapper)).not.toContain('request_speed_tier')
      wrapper.unmount()
    })

    it('creates a new Key with the group default in its single native request', async () => {
      getAvailableGroups.mockResolvedValue([speedGroup({ default_request_speed_tier: 'fast' })])
      const wrapper = await openCreate()
      expect(radio(wrapper, 'fast').element.checked).toBe(true)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0][9]).toBe('fast')
      expect(updateKey).not.toHaveBeenCalled()
      expect(wrapper.find('#key-form').exists()).toBe(false)
      wrapper.unmount()
    })

    it('omits the tier for an ordinary group and hides the selector immediately', async () => {
      const wrapper = await openCreate()
      expect(wrapper.find('[data-testid="request-speed-selector"]').exists()).toBe(true)
      await selectFormGroup(wrapper, 43)
      expect(wrapper.find('[data-testid="request-speed-selector"]').exists()).toBe(false)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0][1]).toBe(43)
      expect(vi.mocked(keysAPI.create).mock.calls[0][9]).toBeUndefined()
      wrapper.unmount()
    })

    it('disables an unavailable tier and rejects a currently unavailable default before create', async () => {
      getAvailableGroups.mockResolvedValue([speedGroup({
        default_request_speed_tier: 'fast', available_request_speed_tiers: ['ultrafast'],
      })])
      const wrapper = await openCreate()
      expect(radio(wrapper, 'fast').element.disabled).toBe(true)
      expect(radio(wrapper, 'ultrafast').element.disabled).toBe(false)
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(wrapper.get('[role="alert"]').text()).toBe('requestSpeed.selectedUnavailable')
      await radio(wrapper, 'ultrafast').setValue()
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(vi.mocked(keysAPI.create).mock.calls[0][9]).toBe('ultrafast')
      wrapper.unmount()
    })

    it('preserves an existing null Key as Ultrafast when the new-Key default becomes Fast', async () => {
      seedKey({ request_speed_tier: null })
      getAvailableGroups.mockResolvedValue([speedGroup({ default_request_speed_tier: 'fast' })])
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(radio(wrapper, 'ultrafast').element.checked).toBe(true)
      await wrapper.get('[data-tour="key-form-name"]').setValue('Rename old key')
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledOnce()
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('request_speed_tier')
      expect(updateKey.mock.calls[0][1].name).toBe('Rename old key')
      wrapper.unmount()
    })

    it('updates a chosen tier together with native Key fields in one request', async () => {
      seedKey({ request_speed_tier: 'ultrafast' })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      await radio(wrapper, 'fast').setValue()
      await wrapper.get('[data-tour="key-form-name"]').setValue('Fast project')
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledOnce()
      expect(updateKey.mock.calls[0]).toEqual([1, expect.objectContaining({
        group_id: 42, name: 'Fast project', request_speed_tier: 'fast',
      })])
      expect(keysAPI.create).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it('allows an unchanged temporarily unavailable tier to retain a Key while renaming it', async () => {
      seedKey({ request_speed_tier: 'fast' })
      getAvailableGroups.mockResolvedValue([speedGroup({ available_request_speed_tiers: ['ultrafast'] })])
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(radio(wrapper, 'fast').element.checked).toBe(true)
      expect(radio(wrapper, 'fast').element.disabled).toBe(true)
      await wrapper.get('[data-tour="key-form-name"]').setValue('Keep existing Fast')
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledOnce()
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('request_speed_tier')
      wrapper.unmount()
    })

    it('resolves the new group default on a native Key group change', async () => {
      seedKey({ group_id: 43, request_speed_tier: null })
      getAvailableGroups.mockResolvedValue([speedGroup({ default_request_speed_tier: 'fast' }), ordinaryGroup])
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.find('[data-testid="request-speed-selector"]').exists()).toBe(false)
      await selectFormGroup(wrapper, 42)
      expect(radio(wrapper, 'fast').element.checked).toBe(true)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledOnce()
      expect(updateKey.mock.calls[0][1]).toMatchObject({ group_id: 42, request_speed_tier: 'fast' })
      wrapper.unmount()
    })

    it('does not carry an old tier into a normal group update', async () => {
      seedKey({ request_speed_tier: 'fast' })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      await selectFormGroup(wrapper, 43)
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledOnce()
      expect(updateKey.mock.calls[0][1]).toMatchObject({ group_id: 43 })
      expect(updateKey.mock.calls[0][1]).not.toHaveProperty('request_speed_tier')
      wrapper.unmount()
    })

    it('keeps the selected tier and form when the native save returns a tier error', async () => {
      const wrapper = await openCreate()
      await radio(wrapper, 'fast').setValue()
      vi.mocked(keysAPI.create).mockRejectedValueOnce({
        status: 400, reason: 'REQUEST_SPEED_UNAVAILABLE', message: 'Fast currently has no configured upstream',
      })
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(wrapper.get('[role="alert"]').text()).toBe('Fast currently has no configured upstream')
      expect(radio(wrapper, 'fast').element.checked).toBe(true)
      expect(showSuccess).not.toHaveBeenCalled()
      expect(updateKey).not.toHaveBeenCalled()
      wrapper.unmount()
    })

    it('refreshes both native Key data and the latest group tier availability', async () => {
      getAvailableGroups.mockResolvedValue([speedGroup({ available_request_speed_tiers: ['ultrafast'] })])
      const wrapper = await mountView()
      getAvailableGroups.mockResolvedValue([speedGroup()])
      listKeys.mockClear()
      getAvailableGroups.mockClear()
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(listKeys).toHaveBeenCalledOnce()
      expect(getAvailableGroups).toHaveBeenCalledOnce()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await selectFormGroup(wrapper, 42)
      expect(radio(wrapper, 'fast').element.disabled).toBe(false)
      wrapper.unmount()
    })
  })

  it('refreshes personal multipliers with group hints and discards late overrides', async () => {
    let finishOld!: (rates: Record<number, number>) => void
    getUserGroupRates.mockReturnValueOnce(new Promise(resolve => { finishOld = resolve }))
    getAvailableGroups.mockResolvedValue([{ id: 3, name: 'Example', platform: 'anthropic' }])
    const wrapper = await mountView()
    try {
      const table = wrapper.getComponent({ name: 'KeyTable' })
      // Do not delay the list on a slow rates request.
      expect(table.props('groups')).toHaveLength(1)
      expect(getUserGroupRates).toHaveBeenCalledOnce()
      getUserGroupRates.mockResolvedValueOnce({ 3: 0.75 })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(getUserGroupRates).toHaveBeenCalledTimes(2)
      expect(table.props('userGroupRates')).toEqual({ 3: 0.75 })
      finishOld({ 3: 0.25 })
      await flushPromises()
      expect(table.props('userGroupRates')).toEqual({ 3: 0.75 })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(table.props('userGroupRates')).toEqual({})
    } finally {
      wrapper.unmount()
    }
  })

  describe('usage stats loading', () => {
    it('renders the key list without waiting for slow usage stats', async () => {
      let resolveUsage!: (value: { stats: Record<string, unknown> }) => void
      getDashboardApiKeysUsage.mockReturnValue(new Promise((resolve) => { resolveUsage = resolve }))
      const wrapper = await mountView()

      const table = wrapper.findComponent({ name: 'DataTable' })
      expect(table.props('loading')).toBe(false)
      expect(table.props('data')).toHaveLength(1)
      expect(wrapper.get('[data-test="usage"]').findAll('.console-placeholder[aria-hidden="true"]')).toHaveLength(2)

      resolveUsage({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0.5, total_actual_cost: 12.25 } },
      })
      await flushPromises()
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      expect(wrapper.get('[data-test="usage"]').text()).toContain('$12.2500')
    })

    it('stops showing usage placeholders when the usage request fails', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
      getDashboardApiKeysUsage.mockRejectedValue(new Error('timeout'))
      const wrapper = await mountView()

      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      const usage = () => wrapper.get('[data-test="usage"]').text()
      expect(usage()).not.toContain('$')
      expect(usage()).toContain('—')

      getDashboardApiKeysUsage.mockResolvedValueOnce({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0, total_actual_cost: 12 } },
      })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).toContain('$0.0000')
      expect(usage()).toContain('$12.0000')

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).not.toContain('$')
      consoleError.mockRestore()
    })
  })

  describe('table, keyboard and mobile interactions', () => {
    afterEach(() => vi.unstubAllGlobals())

    it.each([false, true])('opens the full editor from a smart key group without writing (mobile: %s)', async mobile => {
      const media = window.matchMedia('(min-width: 1024px)')
      vi.stubGlobal('matchMedia', () => ({ ...media, matches: !mobile }))
      vi.stubGlobal('innerWidth', mobile ? 320 : 1200)
      const groups = [7, 8, 9].map(id => ({
        id, name: `Group ${id}`, platform: 'anthropic', status: 'active', subscription_type: 'standard'
      }))
      getAvailableGroups.mockResolvedValue(groups)
      listKeys.mockResolvedValue({ items: [{ ...createApiKey(), group_id: 7, group_ids: [7, 9, 8] }], total: 1 })
      const wrapper = await mountView({ realTable: true })
      try {
        const trigger = wrapper.get('button[title="keys.routing.edit"]')
        expect(trigger.get('[data-test="key-smart-routing-count"]').text()).toContain('+2')
        expect(trigger.get('group-badge-stub').attributes('name')).toBe('Group 7')
        if (mobile) await trigger.trigger('click')
        else await trigger.trigger('keydown', { key: 'ArrowDown' })
        expect(wrapper.get('[data-test="key-smart-routing"]').attributes('aria-checked')).toBe('true')
        expect(wrapper.get('[data-test="smart-routes-toggle"]').attributes('aria-expanded')).toBe('false')
        expect(wrapper.findAll('[data-test="smart-route-item"] group-badge-stub').map(item => item.attributes('name')))
          .toEqual(['Group 9', 'Group 8'])
        expect(document.querySelector('[role="listbox"]')).toBeNull()
        expect(updateKey).not.toHaveBeenCalled()
      } finally {
        wrapper.unmount()
      }
    })

    it('uses the shared mobile cards for selection, copying, editing and group search', async () => {
      const media = window.matchMedia('(min-width: 1024px)')
      vi.stubGlobal('matchMedia', () => ({ ...media, matches: false }))
      vi.stubGlobal('innerWidth', 320)
      vi.stubGlobal('innerHeight', 500)
      getAvailableGroups.mockResolvedValue([
        { id: 7, name: 'Study', platform: 'anthropic', description: null },
        { id: 8, name: 'Work', platform: 'gemini', description: 'Second option' },
      ])
      getPublicSettings.mockResolvedValue({ key_recommended_group_ids: [7] })
      const wrapper = await mountView({ realTable: true })
      try {
        expect(wrapper.get('[data-field="key"]').text()).not.toContain(createApiKey().key)
        await wrapper.get('[data-test="select-row"]').setValue(true)
        await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
        expect(wrapper.getComponent({ name: 'BulkEditKeysModal' }).props('selectedKeys')).toHaveLength(1)
        wrapper.getComponent({ name: 'BulkEditKeysModal' }).vm.$emit('close')
        await wrapper.get('button[title="keys.copyToClipboard"]').trigger('click')
        expect(copyToClipboard).toHaveBeenCalledWith(createApiKey().key, 'keys.copied')

        const trigger = wrapper.get<HTMLButtonElement>('button[title="keys.clickToChangeGroup"]')
        vi.spyOn(trigger.element, 'getBoundingClientRect').mockReturnValue({
          top: 430, bottom: 465, left: 240, right: 310,
        } as DOMRect)
        await trigger.trigger('keydown', { key: 'ArrowDown' })
        await nextTick()
        const panel = document.getElementById(trigger.attributes('aria-controls'))!
        const search = panel.querySelector('input')!
        expect(document.activeElement).toBe(search)
        expect(parseInt(panel.style.left) + parseInt(panel.style.width)).toBeLessThanOrEqual(312)
        expect(panel.style.bottom).toBe('74px')
        expect(panel.querySelectorAll('[role="option"]')).toHaveLength(2)
        search.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
        await nextTick()
        expect(trigger.attributes('aria-expanded')).toBe('false')
        expect(document.activeElement).toBe(trigger.element)
        expect(updateKey).not.toHaveBeenCalled()

        await trigger.trigger('click')
        await nextTick()
        const input = document.querySelector<HTMLInputElement>('input[role="combobox"]')!
        input.value = '  SECOND '
        input.dispatchEvent(new Event('input', { bubbles: true }))
        await nextTick()
        expect(document.querySelectorAll('[role="option"]')).toHaveLength(1)
        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, isComposing: true }))
        expect(updateKey).not.toHaveBeenCalled()
        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
        await flushPromises()
        expect(updateKey).toHaveBeenCalledOnce()
        expect(updateKey).toHaveBeenCalledWith(1, { group_id: 8 })
        await getButtonByText(wrapper, 'common.edit').trigger('click')
        expect(wrapper.get<HTMLInputElement>('#key-form-name').element.value).toBe(createApiKey().name)
      } finally {
        wrapper.unmount()
      }
    })

    it.each([false, true])('keeps IME confirmation in group search (wait for DOM update: %s)', async waitForRender => {
      const key = { ...createApiKey(), group_id: 7 }
      listKeys.mockResolvedValue({ items: [key], total: 1 })
      getAvailableGroups.mockResolvedValue([
        { id: 7, name: '甲组', platform: 'anthropic' },
        { id: 8, name: '新甲组', platform: 'anthropic' },
        { id: 9, name: '新乙组', platform: 'anthropic' },
      ])
      let finish!: () => void
      updateKey.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
      const wrapper = await mountView({ realTable: true })
      try {
        const trigger = wrapper.get<HTMLButtonElement>('button[title="keys.clickToChangeGroup"]')
        await trigger.trigger('click')
        await nextTick()
        const panel = document.getElementById(trigger.attributes('aria-controls'))!
        const input = panel.querySelector('input')!
        input.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
        input.value = 'xin'
        input.dispatchEvent(new InputEvent('input', { bubbles: true, isComposing: true }))
        await nextTick()
        expect(panel.querySelectorAll('[role="option"]')).toHaveLength(3)

        input.value = '新'
        input.dispatchEvent(new CompositionEvent('compositionend', { data: '新', bubbles: true }))
        if (waitForRender) await nextTick()
        const confirmCandidate = new KeyboardEvent('keydown', {
          key: 'Enter', keyCode: 229, isComposing: false, bubbles: true, cancelable: true,
        })
        input.dispatchEvent(confirmCandidate)
        await flushPromises()
        expect(updateKey).not.toHaveBeenCalled()
        expect(listKeys).toHaveBeenCalledOnce()
        expect(confirmCandidate.defaultPrevented).toBe(false)
        expect(trigger.attributes('aria-expanded')).toBe('true')
        expect(document.activeElement).toBe(input)
        expect(input.value).toBe('新')
        expect(panel.querySelectorAll('[role="option"]')).toHaveLength(2)

        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', keyCode: 13, bubbles: true }))
        await nextTick()
        expect(updateKey).toHaveBeenCalledOnce()
        expect(updateKey).toHaveBeenCalledWith(key.id, { group_id: 8 })
        expect(trigger.attributes('aria-expanded')).toBe('false')
        expect(trigger.element.disabled).toBe(true)
        expect(listKeys).toHaveBeenCalledOnce()
        finish()
        await flushPromises()
        expect(listKeys).toHaveBeenCalledTimes(2)
        const refreshed = wrapper.get<HTMLButtonElement>('button[title="keys.clickToChangeGroup"]')
        expect(refreshed.element.disabled).toBe(false)
      } finally {
        wrapper.unmount()
      }
    })

    it('keeps an unflagged Enter inside an active IME session and accepts the next Enter after change', async () => {
      getAvailableGroups.mockResolvedValue([
        { id: 7, name: '甲组', platform: 'anthropic' },
        { id: 8, name: '新组', platform: 'anthropic' },
      ])
      const wrapper = await mountView({ realTable: true })
      try {
        const trigger = wrapper.get('button[title="keys.clickToChangeGroup"]')
        await trigger.trigger('click')
        await nextTick()
        const input = document.querySelector<HTMLInputElement>('input[role="combobox"]')!
        input.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
        input.value = 'xin'
        input.dispatchEvent(new InputEvent('input', { bubbles: true, isComposing: true }))
        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', keyCode: 13, bubbles: true }))
        await nextTick()
        expect(updateKey).not.toHaveBeenCalled()
        expect(document.activeElement).toBe(input)
        expect(trigger.attributes('aria-expanded')).toBe('true')

        input.value = '新'
        input.dispatchEvent(new Event('change', { bubbles: true }))
        await nextTick()
        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', keyCode: 13, bubbles: true }))
        await flushPromises()
        expect(updateKey).toHaveBeenCalledOnce()
        expect(updateKey).toHaveBeenCalledWith(1, { group_id: 8 })
      } finally {
        wrapper.unmount()
      }
    })

    it('ignores IME navigation on the group trigger and in the open picker', async () => {
      getAvailableGroups.mockResolvedValue([
        { id: 7, name: 'First', platform: 'anthropic' },
        { id: 8, name: 'Second', platform: 'anthropic' },
      ])
      const wrapper = await mountView({ realTable: true })
      try {
        const trigger = wrapper.get<HTMLButtonElement>('button[title="keys.clickToChangeGroup"]')
        await trigger.trigger('keydown', { key: 'ArrowDown', isComposing: true })
        expect(trigger.attributes('aria-expanded')).toBe('false')
        await trigger.trigger('keydown', { key: 'ArrowDown' })
        await nextTick()
        const panel = document.getElementById(trigger.attributes('aria-controls'))!
        const input = panel.querySelector('input')!
        const first = panel.querySelector('[role="option"]')!
        for (const key of ['ArrowDown', 'Escape', 'Tab']) {
          const event = new KeyboardEvent('keydown', { key, keyCode: 229, bubbles: true, cancelable: true })
          input.dispatchEvent(event)
          await nextTick()
          expect(event.defaultPrevented).toBe(false)
          expect(document.activeElement).toBe(input)
          expect(trigger.attributes('aria-expanded')).toBe('true')
          expect(input.getAttribute('aria-activedescendant')).toBe(first.id)
        }

        // Dismissing a composing input must not leave its next instance locked.
        input.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true }))
        document.body.click()
        await nextTick()
        expect(trigger.attributes('aria-expanded')).toBe('false')
        await trigger.trigger('click')
        await nextTick()
        const reopened = document.querySelector<HTMLInputElement>('input[role="combobox"]')!
        expect(reopened).not.toBe(input)
        input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
        await nextTick()
        expect(document.activeElement).toBe(reopened)
        reopened.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
        await nextTick()
        expect(trigger.attributes('aria-expanded')).toBe('false')
        expect(document.activeElement).toBe(trigger.element)
        expect(updateKey).not.toHaveBeenCalled()
      } finally {
        wrapper.unmount()
      }
    })

    it('routes a keyboard move to a tiered group through the editor before updating', async () => {
      getAvailableGroups.mockResolvedValue([
        { id: 7, name: 'Current', platform: 'anthropic' },
        {
          id: 9, name: 'Target', platform: 'openai', request_speed_selection_enabled: true,
          default_request_speed_tier: 'fast', available_request_speed_tiers: ['fast', 'ultrafast'],
        },
      ])
      listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), group_id: 7 }], total: 1 })
      const wrapper = await mountView({ realTable: true })
      try {
        await wrapper.get('button[title="keys.clickToChangeGroup"]').trigger('click')
        await nextTick()
        const search = document.querySelector<HTMLInputElement>('input[role="combobox"]')!
        search.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }))
        await nextTick()
        expect(search.getAttribute('aria-activedescendant')).toBe(document.querySelectorAll('[role="option"]')[1].id)
        search.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', keyCode: 229, bubbles: true }))
        await nextTick()
        expect(wrapper.find('#key-form').exists()).toBe(false)
        expect(document.activeElement).toBe(search)
        expect(updateKey).not.toHaveBeenCalled()
        search.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
        await nextTick()
        expect(updateKey).not.toHaveBeenCalled()
        expect(wrapper.getComponent('#key-form-group').props('modelValue')).toBe(9)
        expect(wrapper.get<HTMLInputElement>('input[name="request-speed"][value="fast"]').element.checked).toBe(true)
        await wrapper.get('#key-form').trigger('submit')
        await flushPromises()
        expect(updateKey).toHaveBeenCalledOnce()
        expect(updateKey).toHaveBeenCalledWith(1, expect.objectContaining({ group_id: 9, request_speed_tier: 'fast' }))
      } finally {
        wrapper.unmount()
      }
    })

    it('restores column menu focus on Escape and keeps zero as the ungrouped filter', async () => {
      const wrapper = await mountView({ realTable: true })
      try {
        const trigger = wrapper.get<HTMLButtonElement>('button[title="Column Settings"]')
        await trigger.trigger('click')
        const option = getButtonByText(wrapper, 'Last Used IP')
        expect(option.attributes('aria-pressed')).toBe('false')
        option.element.focus()
        await option.trigger('click')
        expect(option.attributes('aria-pressed')).toBe('true')
        await option.trigger('keydown', { key: 'Escape' })
        expect(trigger.attributes('aria-expanded')).toBe('false')
        expect(document.activeElement).toBe(trigger.element)
        await wrapper.get('[data-test="page-2"]').trigger('click')
        wrapper.findAllComponents({ name: 'Select' })[0].vm.$emit('update:modelValue', 0)
        await flushPromises()
        expect(listKeys).toHaveBeenLastCalledWith(
          1, expect.any(Number), expect.objectContaining({ group_id: 0 }), expect.any(Object)
        )
      } finally {
        wrapper.unmount()
      }
    })
  })

  describe('key mutations and stale responses', () => {
    it('guards toggles and delete confirmation while each write is pending and keeps API errors visible', async () => {
      let finishToggle!: (key: ApiKey) => void
      const key = createApiKey()
      vi.mocked(keysAPI.toggleStatus).mockReturnValueOnce(new Promise(resolve => { finishToggle = resolve }))
      vi.mocked(keysAPI.delete).mockRejectedValueOnce(new Error('Delete unavailable')).mockResolvedValueOnce({ message: 'ok' })
      const wrapper = await mountView()
      try {
        const toggle = getButtonByText(wrapper, 'keys.disable')
        await toggle.trigger('click')
        await toggle.trigger('click')
        expect(keysAPI.toggleStatus).toHaveBeenCalledOnce()
        expect(keysAPI.toggleStatus).toHaveBeenCalledWith(key.id, 'inactive')
        expect((toggle.element as HTMLButtonElement).disabled).toBe(true)
        listKeys.mockResolvedValueOnce({ items: [{ ...key, status: 'inactive' }], total: 1 })
        finishToggle({ ...key, status: 'inactive' })
        await flushPromises()
        expect(getButtonByText(wrapper, 'keys.enable').exists()).toBe(true)

        await getButtonByText(wrapper, 'common.delete').trigger('click')
        const confirm = wrapper.getComponent({ name: 'ConfirmDialog' })
        expect(confirm.props('show')).toBe(true)
        confirm.vm.$emit('cancel')
        await nextTick()
        expect(keysAPI.delete).not.toHaveBeenCalled()
        await getButtonByText(wrapper, 'common.delete').trigger('click')
        confirm.vm.$emit('confirm')
        confirm.vm.$emit('confirm')
        await flushPromises()
        expect(keysAPI.delete).toHaveBeenCalledOnce()
        expect(keysAPI.delete).toHaveBeenCalledWith(key.id)
        expect(showError).toHaveBeenCalledWith('Delete unavailable')
        expect(confirm.props('show')).toBe(true)
        listKeys.mockResolvedValueOnce({ items: [], total: 0 })
        confirm.vm.$emit('confirm')
        await flushPromises()
        expect(confirm.props('show')).toBe(false)
        expect(wrapper.getComponent({ name: 'DataTable' }).props('data')).toEqual([])
      } finally {
        wrapper.unmount()
      }
    })

    it('ignores superseded pages, usage and group metadata, and aborts on unmount', async () => {
      let resolveList!: (value: unknown) => void
      let resolveGroups!: (value: unknown) => void
      let resolveStats!: (value: unknown) => void
      listKeys.mockReturnValueOnce(new Promise(resolve => { resolveList = resolve }))
      getAvailableGroups.mockReturnValueOnce(new Promise(resolve => { resolveGroups = resolve }))
      getDashboardApiKeysUsage.mockReturnValueOnce(new Promise(resolve => { resolveStats = resolve }))
      const wrapper = await mountView()
      const firstSignal = listKeys.mock.calls[0][3].signal
      wrapper.getComponent({ name: 'SearchInput' }).vm.$emit('search')
      await flushPromises()
      expect(firstSignal.aborted).toBe(true)
      const statsSignal = getDashboardApiKeysUsage.mock.calls[0][1].signal
      getAvailableGroups.mockResolvedValueOnce([{ id: 3, name: 'Recent', platform: 'gemini' }])
      getDashboardApiKeysUsage.mockResolvedValueOnce({ stats: { 1: { today_actual_cost: 0, total_actual_cost: 2 } } })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(statsSignal.aborted).toBe(true)
      resolveList({ items: [], total: 0 })
      resolveGroups([{ id: 4, name: 'Older' }])
      resolveStats({ stats: { 1: { today_actual_cost: 1, total_actual_cost: 9 } } })
      await flushPromises()
      expect(wrapper.get('[data-test="usage"]').text()).toContain('$2.0000')
      expect(wrapper.findAllComponents({ name: 'Select' })[0].props('options')).toContainEqual({ value: 3, label: 'Recent' })
      expect(showError).not.toHaveBeenCalled()
      const lastSignal = getDashboardApiKeysUsage.mock.calls.at(-1)![1].signal
      wrapper.unmount()
      expect(lastSignal.aborted).toBe(true)
    })

    it('submits creation once with custom text, normalized IP lists, quota, all windows and whole days', async () => {
      getAvailableGroups.mockResolvedValue([{ id: 1, name: 'Sample', platform: 'anthropic' }])
      let finish!: (key: ApiKey) => void
      vi.mocked(keysAPI.create).mockReturnValueOnce(new Promise(resolve => { finish = resolve }))
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      await wrapper.get('#key-form-name').setValue('Example')
      wrapper.getComponent('#key-form-group').vm.$emit('update:modelValue', 1)
      await wrapper.get('[data-test="key-more-settings-toggle"]').trigger('click')
      for (const label of ['key-form-custom-key-label', 'key-ip-label', 'key-rate-label', 'key-expiry-label']) {
        await wrapper.get(`[role="switch"][aria-labelledby="${label}"]`).trigger('click')
      }
      await wrapper.get('input[aria-labelledby="key-form-custom-key-label"]').setValue('SAMPLE_CUSTOM_VALUE')
      await wrapper.get('#ip_whitelist').setValue(' 192.0.2.1 \n\n 192.0.2.2')
      await wrapper.get('#ip_blacklist').setValue(' 192.0.2.3 ')
      await wrapper.get('#key-quota').setValue('9')
      await wrapper.get('#rate_limit_5h').setValue('1')
      await wrapper.get('#rate_limit_1d').setValue('2')
      await wrapper.get('#rate_limit_7d').setValue('3')
      const tomorrow = new Date(Date.now() + 36 * 3_600_000)
      const date = new Date(tomorrow.getTime() - tomorrow.getTimezoneOffset() * 60_000).toISOString().slice(0, 16)
      await wrapper.get('#key-expiration-date').setValue(date)
      await wrapper.get('#key-form').trigger('submit')
      await wrapper.get('#key-form').trigger('submit')
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      expect(wrapper.get<HTMLButtonElement>('[data-tour="key-form-submit"]').element.disabled).toBe(true)
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(keysAPI.create).toHaveBeenCalledWith(
        'Example', 1, 'SAMPLE_CUSTOM_VALUE', ['192.0.2.1', '192.0.2.2'], ['192.0.2.3'], 9, 2,
        { rate_limit_5h: 1, rate_limit_1d: 2, rate_limit_7d: 3 }, undefined, undefined, 'inherit'
      )
      finish(createApiKey())
      await flushPromises()
      expect(wrapper.find('#key-form').exists()).toBe(false)
      expect(showSuccess).toHaveBeenCalledOnce()
      wrapper.unmount()
    })

    it.each(['expired', 'quota_exhausted'] as const)('preserves %s while editing limits and clearing restrictions', async status => {
      listKeys.mockResolvedValueOnce({ items: [{
        ...createApiKey(), status, group_id: 1, ip_whitelist: ['192.0.2.1'], ip_blacklist: ['192.0.2.2'],
        rate_limit_5h: 1, rate_limit_1d: 2, rate_limit_7d: 3, quota: 4, expires_at: '2030-01-02T00:00:00Z',
      }], total: 1 })
      const wrapper = await mountView()
      await getButtonByText(wrapper, 'common.edit').trigger('click')
      expect(wrapper.get<HTMLTextAreaElement>('#ip_whitelist').element.value).toBe('192.0.2.1')
      expect(wrapper.get<HTMLInputElement>('#rate_limit_7d').element.value).toBe('3')
      await wrapper.get('[role="switch"][aria-labelledby="key-ip-label"]').trigger('click')
      await wrapper.get('[role="switch"][aria-labelledby="key-rate-label"]').trigger('click')
      await wrapper.get('#key-quota').setValue('')
      const date = '2031-02-03T04:05'
      await wrapper.get('#key-expiration-date').setValue(date)
      if (status === 'quota_exhausted') await wrapper.get('[role="switch"][aria-labelledby="key-expiry-label"]').trigger('click')
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(updateKey).toHaveBeenCalledOnce()
      expect(updateKey).toHaveBeenCalledWith(1, {
        name: createApiKey().name, group_id: 1, quota: 0, ip_whitelist: [], ip_blacklist: [],
        rate_limit_5h: 0, rate_limit_1d: 0, rate_limit_7d: 0,
        expires_at: status === 'expired' ? new Date(date).toISOString() : '',
      })
      wrapper.unmount()
    })

    it('keeps a different draft open when a rate reset finishes after closing its editor', async () => {
      const first = { ...createApiKey(), rate_limit_5h: 4, usage_5h: 1, group_id: 1 }
      const second = { ...createApiKey(), name: 'Another', id: 2, group_id: 1 }
      listKeys.mockResolvedValue({ items: [first, second], total: 2 })
      let finish!: () => void
      updateKey.mockReturnValueOnce(new Promise<void>(resolve => { finish = resolve }))
      const wrapper = await mountView()
      const edits = wrapper.findAll('button').filter(button => button.text().includes('common.edit'))
      await edits[0].trigger('click')
      await getButtonByText(wrapper, 'keys.resetRateLimitUsage').trigger('click')
      wrapper.getComponent({ name: 'ConfirmDialog' }).vm.$emit('confirm')
      await nextTick()
      expect(updateKey).toHaveBeenCalledWith(1, { reset_rate_limit_usage: true })
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await edits[1].trigger('click')
      await wrapper.get('#key-form-name').setValue('Other draft')
      finish()
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('#key-form-name').element.value).toBe('Other draft')
      await wrapper.get('#key-form').trigger('submit')
      expect(updateKey).toHaveBeenLastCalledWith(2, expect.objectContaining({ name: 'Other draft' }))
      expect(showError).not.toHaveBeenCalled()
      wrapper.unmount()
    })
  })
})
