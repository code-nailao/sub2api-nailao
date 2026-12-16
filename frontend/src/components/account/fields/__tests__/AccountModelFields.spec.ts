import { defineComponent, ref } from 'vue'
import { mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { getPresetMappingsByPlatform, type ModelMappingEntry } from '@/composables/useModelWhitelist'
import AccountModelFields from '../AccountModelFields.vue'
import ModelMappingEditor from '../ModelMappingEditor.vue'
import { useAccountModels } from '../useAccountModels'

const showInfo = vi.hoisted(() => vi.fn())
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showInfo }) }))
vi.mock('@/api/admin/accounts', () => ({ getAntigravityDefaultModelMapping: vi.fn() }))
vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key })
}))

const mounted: VueWrapper[] = []
afterEach(() => {
  mounted.splice(0).forEach(wrapper => wrapper.unmount())
  showInfo.mockClear()
})

function open(kind: 'apikey' | 'bedrock' | 'antigravity', rows: ModelMappingEntry[], editing = false) {
  const mappings = ref(rows)
  const wrapper = mount(defineComponent({
    components: { AccountModelFields, ModelMappingEditor },
    setup: () => ({ kind, editing, mappings, allowed: ref([]), mode: ref('mapping') }),
    template: `
      <ModelMappingEditor v-if="kind === 'antigravity'" v-model="mappings" preset-platform="antigravity" />
      <AccountModelFields v-else v-model:mappings="mappings" v-model:mode="mode" v-model:allowed-models="allowed"
        :editing="editing" :kind="kind" platform="anthropic" />
    `
  }), { attachTo: document.body, global: { stubs: { ModelWhitelistSelector: true, Icon: true } } })
  mounted.push(wrapper)
  return { wrapper, mappings }
}

describe('controlled mapping rows', () => {
  it('keeps the same focused input through composition, parent updates and deletion of a preceding row', async () => {
    const original = [{ from: 'first', to: 'one' }, { from: 'second', to: 'two' }]
    const { wrapper, mappings } = open('apikey', original, true)
    const input = wrapper.findAll<HTMLInputElement>('input[placeholder="admin.accounts.requestModel"]')[1]
    input.element.focus()
    await input.trigger('compositionstart')
    input.element.value = '草稿'
    await input.trigger('input')
    expect(mappings.value[1].from).toBe('second')
    await input.trigger('compositionend')
    expect(mappings.value[1].from).toBe('草稿')
    expect(document.activeElement).toBe(input.element)
    await input.setValue('更新')
    await wrapper.get('button[title="common.delete"]').trigger('click')
    expect(mappings.value).toEqual([{ from: '更新', to: 'two' }])
    expect(document.activeElement).toBe(input.element)
    expect(original[1].from).toBe('second')
    const toggle = wrapper.findAll('button').find(item => item.text() === 'admin.accounts.modelWhitelist')!
    await toggle.trigger('click')
    expect(wrapper.text()).not.toContain('admin.accounts.supportsAllModels')
    expect(wrapper.getComponent({ name: 'ModelWhitelistSelector' }).props('modelMappings')).toEqual(mappings.value)
  })

  it('validates wildcard sources and targets only in the mapping-only editor', async () => {
    const { wrapper } = open('antigravity', [{ from: 'bad*name', to: 'bad*' }])
    expect(wrapper.text()).toContain('admin.accounts.wildcardOnlyAtEnd')
    expect(wrapper.text()).toContain('admin.accounts.targetNoWildcard')
    const [from, to] = wrapper.findAll('input')
    await from.setValue('good*')
    await to.setValue('good')
    expect(wrapper.find('[aria-invalid="true"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('admin.accounts.wildcardOnlyAtEnd')
    expect(wrapper.text()).not.toContain('admin.accounts.targetNoWildcard')
  })

  it.each([false, true])('preserves Bedrock preset insertion behavior for editing=%s', async editing => {
    const { wrapper, mappings } = open('bedrock', [], editing)
    const { label, from, to } = getPresetMappingsByPlatform('bedrock')[0]
    const preset = wrapper.findAll('button').find(button => button.text() === `+ ${label}`)!
    await preset.trigger('click')
    await preset.trigger('click')
    expect(mappings.value).toEqual(editing ? [{ from, to }, { from, to }] : [{ from, to }])
    expect(showInfo).toHaveBeenCalledTimes(editing ? 0 : 1)
  })
})

describe('model policy serialization', () => {
  it.each(['create', 'edit'] as const)('keeps the %s tab policy separate from compact and mapping-only fields', action => {
    const policy = useAccountModels(action)
    policy.loadModelRestrictionFromMapping({ allowed: 'allowed', alias: 'target' })
    policy.openAICompactModelMappings.value = [{ from: 'small', to: 'compact' }]
    policy.antigravityModelMappings.value = [{ from: 'family-*', to: 'chosen' }]
    const combined = { allowed: 'allowed', alias: 'target' }
    expect(policy.modelRestrictionMode.value).toBe('whitelist')
    expect(policy.buildModelRestrictionMapping()).toEqual(action === 'create' ? { allowed: 'allowed' } : combined)
    policy.modelRestrictionMode.value = 'mapping'
    expect(policy.buildModelRestrictionMapping()).toEqual(action === 'create' ? { alias: 'target' } : combined)
    expect(policy.buildOpenAICompactModelMapping()).toEqual({ small: 'compact' })
    expect(policy.buildAntigravityModelMapping()).toEqual({ 'family-*': 'chosen' })
  })
})
