import { mount, type VueWrapper } from '@vue/test-utils'
import { nextTick, reactive } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ModelPlazaGroup } from '@/api/modelPlaza'
import SourcesModelPlazaContent from '../SourcesModelPlazaContent.vue'
import PlazaToolbar from '../../../../../../extensions/sources-ui/model-plaza/PlazaToolbar.vue'
import PlazaExportMenu from '../PlazaExportMenu.vue'
import { plazaRouter } from './plazaRouter'
import RecommendedGroupScope from '../../../../../../extensions/sources-ui/RecommendedGroupScope.vue'

const { appState } = vi.hoisted(() => ({
  appState: {
    cachedPublicSettings: null as null | {
      key_recommended_group_ids: number[]
      key_recommended_label: string
    }
  }
}))
vi.mock('@/stores/app', async () => {
  const { reactive } = await import('vue')
  const state = reactive(appState)
  return { useAppStore: () => state }
})
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAuthenticated: true }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard: vi.fn() }) }))
vi.mock('vue-i18n', () => {
  const labels: Record<string, string> = {
    'keys.groupScope.recommendedDefault': '站长推荐',
    'keys.groupScope.all': '全部分组',
    'keys.groupScope.aria': '分组范围'
  }
  return { useI18n: () => ({ t: (key: string) => labels[key] || key }) }
})

const settings = reactive(appState)

function group(id: number, platform: string): ModelPlazaGroup {
  return {
    id, name: `Group ${id}`, description: '', platform, subscription_type: 'standard',
    rate_multiplier: 1, peak_rate_enabled: false, peak_start: '', peak_end: '',
    peak_rate_multiplier: 1, is_exclusive: false, image_rate_independent: false,
    image_rate_multiplier: 1, video_rate_independent: false, video_rate_multiplier: 1,
    long_context_pricing_enabled: true,
    models: [{ name: `model-${id}`, platform, pricing: null, official_pricing: null }]
  }
}

describe('Main model plaza recommendation scope', () => {
  let wrapper: VueWrapper | undefined
  const catalog = [group(1, 'openai'), group(2, 'anthropic')]

  beforeEach(() => { settings.cachedPublicSettings = null })
  afterEach(() => { wrapper?.unmount(); wrapper = undefined })

  function mountContent() {
    wrapper = mount(SourcesModelPlazaContent, {
      props: { response: { description: '', groups: catalog }, loading: false },
      global: { plugins: [plazaRouter()], stubs: { Icon: true, PlazaResults: true } }
    })
    return wrapper
  }

  function recommend(ids = [1], label = '自用推荐') {
    settings.cachedPublicSettings = {
      key_recommended_group_ids: ids, key_recommended_label: label
    }
  }

  it('starts with the complete catalog even when recommendations already exist', () => {
    recommend()
    const content = mountContent()
    const toolbar = content.getComponent(PlazaToolbar)
    const scope = content.getComponent(RecommendedGroupScope)
    expect(toolbar.props('scope')).toBe('all')
    expect(toolbar.props('groups')).toEqual(catalog)
    expect(toolbar.props('totalModels')).toBe(2)
    expect(scope.get('button[aria-pressed="true"]').text()).toBe('全部分组')
  })

  it('defaults to official prices and switches references without changing its export rows', async () => {
    const content = mountContent()
    const officialSwitch = content.get<HTMLInputElement>('[role="switch"]')
    const exportMenu = content.getComponent(PlazaExportMenu)
    expect(officialSwitch.element.checked).toBe(true)
    expect(content.getComponent({ name: 'PlazaResults' }).props('showOfficial')).toBe(true)
    await officialSwitch.setValue(false)
    expect(content.getComponent({ name: 'PlazaResults' }).props('showOfficial')).toBe(false)
    expect(exportMenu.props('rows')).toHaveLength(2)
    expect(exportMenu.find('summary').exists()).toBe(true)
  })

  it('keeps the complete catalog when recommendation settings arrive asynchronously', async () => {
    const content = mountContent()
    expect(content.find('[role="group"][aria-label="分组范围"]').exists()).toBe(false)
    recommend()
    await nextTick()
    const toolbar = content.getComponent(PlazaToolbar)
    expect(toolbar.props('scope')).toBe('all')
    expect(toolbar.props('groups')).toEqual(catalog)
    expect(toolbar.props('totalModels')).toBe(2)
    expect(content.getComponent(RecommendedGroupScope).get('button[aria-pressed="true"]').text()).toBe('全部分组')
  })

  it('narrows the view after clicking recommendations while complete exports keep every authorized group', async () => {
    recommend([1, 999], '  自用推荐  ')
    const content = mountContent()
    const toolbar = content.getComponent(PlazaToolbar)
    const scope = content.getComponent(RecommendedGroupScope)
    const exportMenu = content.getComponent(PlazaExportMenu)
    await scope.get('button[aria-pressed="false"]').trigger('click')
    expect(toolbar.props('scope')).toBe('recommended')
    expect(toolbar.props('groups')).toEqual([catalog[0]])
    expect(toolbar.props('totalModels')).toBe(1)
    expect(exportMenu.props('allRows').map((row) => row.name).sort()).toEqual(['model-1', 'model-2'])
    expect(exportMenu.props('response')?.groups).toEqual(catalog)
    expect(exportMenu.props('rows').map((row) => row.name)).toEqual(['model-1'])
    expect(scope.get('button[aria-pressed="true"]').text()).toBe('自用推荐')
    await scope.get('button[aria-pressed="false"]').trigger('click')
    expect(toolbar.props('scope')).toBe('all')
    expect(toolbar.props('groups')).toEqual(catalog)
    expect(exportMenu.props('allRows')).toHaveLength(2)
  })

  it('clears a group and platform that leave scope while preserving the search query', async () => {
    recommend()
    const content = mountContent()
    const toolbar = content.getComponent(PlazaToolbar)
    await toolbar.get('[data-group-choice="2"]').trigger('click')
    await toolbar.get('input[type="text"]').setValue('model')
    expect(toolbar.props('groupId')).toBe(2)
    expect(toolbar.props('platform')).toBe('anthropic')
    await content.getComponent(RecommendedGroupScope).get('button[aria-pressed="false"]').trigger('click')
    expect(toolbar.props('groupId')).toBe('all')
    expect(toolbar.props('platform')).toBe('all')
    expect(toolbar.props('search')).toBe('model')
    expect(content.getComponent(PlazaExportMenu).props('rows').map((row) => row.name)).toEqual(['model-1'])
  })

  it.each([{ ids: [] }, { ids: [999] }])('hides recommendations with no visible match: $ids', ({ ids }) => {
    recommend(ids)
    const content = mountContent()
    const toolbar = content.getComponent(PlazaToolbar)
    expect(toolbar.props('recommendationAvailable')).toBe(false)
    expect(toolbar.props('groups')).toEqual(catalog)
    expect(content.find('[role="group"][aria-label="分组范围"]').exists()).toBe(false)
    expect(toolbar.find('input[type="text"]').exists()).toBe(true)
  })
})
