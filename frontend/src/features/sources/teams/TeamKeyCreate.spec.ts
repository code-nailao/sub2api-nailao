import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick, reactive } from 'vue'
import { createI18n } from 'vue-i18n'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import Select from '@/components/common/Select.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import zh from '@/i18n/locales/zh/console'
import en from '@/i18n/locales/en/console'
import { KEY_GROUP_SCOPE_STORAGE_KEY } from '@/utils/recommendedGroups'
import { platformLabel } from '@/utils/platformColors'
import TeamKeys from './TeamKeys.vue'
import TeamKeyCreate from './TeamKeyCreate.vue'
import { teamAPI, type Team, type TeamGroup } from './api'

const { get, post, fetchPublicSettings } = vi.hoisted(() => ({
  get: vi.fn(), post: vi.fn(), fetchPublicSettings: vi.fn(),
}))
const auth = reactive({user: {id: 1}})
const settings = reactive({key_recommended_group_ids: [] as number[], key_recommended_label: ''})
vi.mock('@/api/client', () => ({ apiClient: { get, post } }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({cachedPublicSettings: settings, fetchPublicSettings}) }))
vi.mock('./ActionDialog.vue', () => ({ default: {
  props: ['submit', 'disabled'], emits: ['done', 'close'],
  template: '<form><slot /><button class="confirm" :disabled="disabled">Confirm</button></form>',
} }))
vi.mock('./SecretDialog.vue', () => ({ default: {template: '<div class="masked" />'} }))

const team = { id: 7, name: 'Lab', my_role: 'owner' } as Team
const groups: TeamGroup[] = [
  { id: 1, name: 'Alpha', platform: 'anthropic', rate_multiplier: 1, group_version: 'v-a' },
  { id: 2, name: 'Beta', platform: 'openai', rate_multiplier: 2, group_version: 'v-b' },
  { id: 3, name: 'Gamma', platform: 'deepseek', rate_multiplier: 1, group_version: 'v-c' },
  { id: 4, name: 'Delta', platform: 'kimi', rate_multiplier: 1.5, group_version: 'v-d' },
  { id: 5, name: 'Shared', platform: 'openai', rate_multiplier: 1.25, group_version: 'v-e' },
]
const global = { plugins: [createI18n({legacy: false, locale: 'zh', messages: {zh, en}})] }
const recommended = '[data-test="key-group-scope-recommended"]'
const all = '[data-test="key-group-scope-all"]'
const cards = '.team-key-platforms input'
const dialog = {name: 'ActionDialog'}
enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  localStorage.clear()
  auth.user.id = 1
  settings.key_recommended_group_ids = [2, 4, 99]
  settings.key_recommended_label = ' Curated '
  get.mockResolvedValue({data: groups})
})
afterEach(() => {
  document.body.innerHTML = ''
  localStorage.clear()
})

async function render() {
  const view = mount(TeamKeyCreate, {props: {team}, global, attachTo: document.body})
  await flushPromises()
  await view.get('#team-key-name').setValue('Demo')
  return view
}

describe('team key creation', () => {
  it('shares scope, labels and provider classification, showing only granted platforms', async () => {
    const view = await render()
    expect(fetchPublicSettings).toHaveBeenCalledWith(true)
    expect(get.mock.calls.map(([url]) => url)).toEqual(['/teams/7/groups'])
    expect(view.get(recommended).text()).toBe('Curated')
    expect(view.get(recommended).attributes('aria-pressed')).toBe('true')
    expect(view.findAll(cards).map(el => el.attributes('value'))).toEqual(['openai','domestic'])
    expect(view.findAllComponents(PlatformIcon).map(c => c.props('platform'))).toEqual(['openai','kimi'])
    expect(view.getComponent(Select).props('options').map(item => item.value)).toEqual([2])
    await view.get(all).trigger('click')
    expect(localStorage.getItem(KEY_GROUP_SCOPE_STORAGE_KEY)).toBe('all')
    expect(view.findAll(cards)).toHaveLength(3)
    expect(view.getComponent(Select).props('options').map(item => item.value)).toEqual([2,5])
    expect(view.get('input[value="openai"]').element.parentElement?.textContent).toContain('2')
    settings.key_recommended_label = 'Updated'
    await nextTick()
    expect(view.get(recommended).text()).toBe('Updated')
    settings.key_recommended_label = ' '
    await nextTick()
    expect(view.get(recommended).text()).toBe(zh.keys.groupScope.recommendedDefault)
  })

  it('excludes bound groups even when recommended and the published catalog is empty', async () => {
    get.mockResolvedValue({data: [{ ...groups[1], group_version: undefined, model_hub: { models: [] } }, groups[4]]})
    const view = await render()
    expect(view.find(recommended).exists()).toBe(false)
    expect(view.find('[role=alert]').exists()).toBe(false)
    expect(view.getComponent(Select).props('options').map(item => item.value)).toEqual([5])
  })

  it('falls back to all groups without a switch or an invented platform when no recommendation is usable', async () => {
    settings.key_recommended_group_ids = [99]
    get.mockResolvedValue({data: [groups[0], groups[1], {...groups[4], platform: ''}]})
    const view = await render()
    expect(view.find(all).exists()).toBe(false)
    expect(view.findAll(cards)).toHaveLength(2)
    expect(view.getComponent(Select).props('options').map(item => item.value)).toEqual([1])
    settings.key_recommended_group_ids = [2]
    await nextTick()
    expect(view.findAll(cards).map(el => el.attributes('value'))).toEqual(['openai'])
    expect(view.getComponent(Select).props('options').map(item => item.value)).toEqual([2])
  })

  it('clears a previously valid selection on scope change, provider change and a settings refresh', async () => {
    localStorage.setItem(KEY_GROUP_SCOPE_STORAGE_KEY, 'all')
    const view = await render()
    const choose = async (id: number) => {
      view.getComponent(Select).vm.$emit('update:modelValue', id)
      await nextTick()
    }
    await choose(1)
    expect(view.get('.confirm').attributes('disabled')).toBeUndefined()
    await view.get(recommended).trigger('click')
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    await choose(2)
    await view.get('input[value="domestic"]').setValue()
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    await choose(4)
    settings.key_recommended_group_ids = [1]
    await nextTick()
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    await choose(99)
    expect(view.get('.confirm').attributes('disabled')).toBeDefined()
    expect(post).not.toHaveBeenCalled()
  })

  it('uses the searchable personal selector and submits only one rechecked group', async () => {
    const view = await render()
    await view.get('#team-key-group').trigger('keydown', {key:'ArrowDown'})
    await flushPromises()
    const search = document.querySelector<HTMLInputElement>('.select-search-input')!
    expect(document.activeElement).toBe(search)
    search.value = platformLabel(groups[1].platform)
    search.dispatchEvent(new Event('input', {bubbles:true}))
    await nextTick()
    const option = document.querySelector('[role=option]')!
    expect(option.textContent).toContain('Beta')
    expect(option.textContent).toContain(platformLabel(groups[1].platform))
    expect(option.textContent).toContain('2x')
    search.dispatchEvent(new KeyboardEvent('keydown', {key:'Enter',bubbles:true,cancelable:true}))
    await flushPromises()
    expect(view.getComponent(Select).props('modelValue')).toBe(2)
    post.mockResolvedValue({data: {key: crypto.randomUUID()}})
    await view.getComponent(dialog).props('submit')()
    view.getComponent(dialog).vm.$emit('done')
    await nextTick()
    expect(get.mock.calls.map(([url])=>url)).toEqual(['/teams/7/groups','/teams/7/groups'])
    expect(post.mock.calls).toEqual([['/teams/7/api-keys', {name:'Demo', group_id:2, quota:0},
      {headers: {'X-Team-Group-Version': 'v-b'}}]])
    expect(view.find('.masked').exists()).toBe(true)
    expect(view.emitted('created')).toEqual([[]])
  })

  it.each([
    ['bound to a hub', [{...groups[1], model_hub: { models: [] }}]],
    ['removed', []],
    ['renamed', [{...groups[1], name:'New'}]],
    ['different platform', [{...groups[1], platform:'gemini'}]],
    ['different multiplier', [{...groups[1], rate_multiplier: 3}]],
    ['version-only change', [{...groups[1], group_version: 'v-next'}]],
    ['missing version', [{...groups[1], group_version: undefined}]],
  ])('rejects a stale choice before issuing after %s', async (_cause, next) => {
    const view = await render()
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    get.mockResolvedValueOnce({data:next})
    await expect(view.getComponent(dialog).props('submit')()).rejects.toMatchObject({reason:'TEAM_GROUP_CHANGED'})
    expect(post).not.toHaveBeenCalled()
    expect(view.get('.confirm').attributes('disabled')).toBeDefined()
  })

  it.each([undefined, null, '', '  ', 7, 'old,new', 'a\nb'])('prevents submission without a usable single version (%s)', async version => {
    get.mockResolvedValue({data: [{...groups[1], group_version: version}]})
    const view = await render()
    expect(view.findComponent(Select).exists()).toBe(false)
    expect(view.get('[role=alert]').text()).toContain('版本')
    expect(view.get('.confirm').attributes('disabled')).toBeDefined()
    await expect(teamAPI(team.id).issue({name:'Demo', group_id:2, quota:0}, version as string))
      .rejects.toMatchObject({reason:'TEAM_GROUP_CHANGED'})
    expect(post).not.toHaveBeenCalled()
  })

  it('requires an explicit new choice when the version changes on manual refresh', async () => {
    const original = {...groups[1]}
    get.mockResolvedValue({data: [original]})
    const view = await render()
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    const refresh = view.findAll('button').find(b => b.text() === '刷新分组')!
    await refresh.trigger('click')
    await flushPromises()
    expect(view.getComponent(Select).props('modelValue')).toBe(2)
    const latest = {...original, group_version: 'v-later'}
    get.mockResolvedValue({data: [latest]})
    await refresh.trigger('click')
    await flushPromises()
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    expect(view.get('[role=alert]').text()).toContain('重新选择')
    expect(post).not.toHaveBeenCalled()
  })

  it('preserves the choice across step-up but refuses a changed version even when display fields are identical', async () => {
    const view = await render()
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    const submit = view.getComponent(dialog).props('submit')
    const challenge = { status:403, reason:'STEP_UP_REQUIRED' }
    post.mockRejectedValueOnce(challenge)
    await expect(submit()).rejects.toBe(challenge)
    get.mockResolvedValueOnce({data:[{...groups[1], group_version:'different'}]})
    await expect(submit()).rejects.toMatchObject({reason:'TEAM_GROUP_CHANGED'})
    expect(post.mock.calls).toEqual([['/teams/7/api-keys', {name:'Demo', group_id:2, quota:0},
      {headers:{'X-Team-Group-Version':'v-b'}}]])
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
  })

  it('pins the version rather than keeping a live reference to a cached list row', async () => {
    const row = {...groups[1]}
    get.mockResolvedValue({data:[row]})
    const view = await render()
    view.getComponent(Select).vm.$emit('update:modelValue', row.id)
    await nextTick()
    row.group_version = 'changed-in-place'
    await expect(view.getComponent(dialog).props('submit')()).rejects.toMatchObject({reason:'TEAM_GROUP_CHANGED'})
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    expect(post).not.toHaveBeenCalled()
  })

  it.each(['reason', 'code'])('does not retry a late 409 via %s, refreshes the list and preserves the draft', async marker => {
    const view = await render()
    await view.get('#team-key-quota').setValue('7.5')
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    const submit = view.getComponent(dialog).props('submit')
    let reject!: (error: object) => void
    post.mockReturnValueOnce(new Promise((_resolve, fail) => { reject = fail }))
    const issuing = submit()
    await flushPromises()
    const body = {name:'Demo', group_id:2, quota:7.5}
    expect(post.mock.calls).toEqual([['/teams/7/api-keys', body, {headers:{'X-Team-Group-Version':'v-b'}}]])
    get.mockResolvedValue({data:[{...groups[1], group_version:'revised'}]})
    reject({status:409, [marker]:'TEAM_GROUP_CHANGED'})
    await expect(issuing).rejects.toMatchObject({reason:'TEAM_GROUP_CHANGED'})
    await flushPromises()
    expect(get).toHaveBeenCalledTimes(3)
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    expect(view.get<HTMLInputElement>('#team-key-name').element.value).toBe('Demo')
    expect(view.get<HTMLInputElement>('#team-key-quota').element.value).toBe('7.5')
    expect(view.get('.confirm').attributes('disabled')).toBeDefined()
    expect(view.find('.masked').exists()).toBe(false)
    await expect(submit()).rejects.toMatchObject({reason:'TEAM_GROUP_CHANGED'})
    expect(post).toHaveBeenCalledTimes(1)
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    post.mockResolvedValueOnce({data:{key:crypto.randomUUID()}})
    await submit()
    expect(post.mock.calls[1]).toEqual(['/teams/7/api-keys', body, {headers:{'X-Team-Group-Version':'revised'}}])
  })

  it('leaves unrelated conflicts alone', async () => {
    const view = await render()
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    const limit = {status:409, reason:'TEAM_LIMIT'}
    post.mockRejectedValueOnce(limit)
    await expect(view.getComponent(dialog).props('submit')()).rejects.toBe(limit)
    expect(view.getComponent(Select).props('modelValue')).toBe(2)
    expect(get).toHaveBeenCalledTimes(2)
  })

  it('reloads on denial and does not preserve the denied selection', async () => {
    const view = await render()
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    post.mockRejectedValueOnce({status:403})
    await expect(view.getComponent(dialog).props('submit')()).rejects.toMatchObject({reason:'TEAM_GROUP_DENIED'})
    expect(view.getComponent(Select).props('modelValue')).toBeUndefined()
    expect(get).toHaveBeenCalledTimes(3)
  })

  it('keeps a step-up challenge distinct from denial and rechecks the group after verification', async () => {
    const view = await render()
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    const challenge = {status:403, reason:'STEP_UP_REQUIRED'}
    post.mockRejectedValueOnce(challenge)
    const submit = view.getComponent(dialog).props('submit')
    await expect(submit()).rejects.toBe(challenge)
    expect(view.getComponent(Select).props('modelValue')).toBe(2)
    get.mockResolvedValueOnce({data:[]})
    await expect(submit()).rejects.toMatchObject({reason:'TEAM_GROUP_CHANGED'})
    expect(post).toHaveBeenCalledTimes(1)
  })

  it('does not reopen a member draft after creation privileges have been revoked', async () => {
    const member = {...team, my_role:'member' as const, allow_member_key_creation:true}
    get.mockResolvedValueOnce({data: {items:[], total:0, pages:1, page:1}})
    const view = mount(TeamKeys, {props:{team:member}, global})
    await flushPromises()
    await view.get('button').trigger('click')
    await flushPromises()
    expect(view.findComponent(TeamKeyCreate).exists()).toBe(true)
    await view.setProps({team: {...member, allow_member_key_creation:false}})
    expect(view.findComponent(TeamKeyCreate).exists()).toBe(false)
    expect(view.find('button').exists()).toBe(false)
    await view.setProps({team:member})
    expect(view.findComponent(TeamKeyCreate).exists()).toBe(false)
    expect(post).not.toHaveBeenCalled()
  })

  it('keeps empty or unavailable scopes closed for submission and permits a manual refresh', async () => {
    get.mockRejectedValueOnce({status:503}).mockResolvedValueOnce({data:[]})
    const view = await render()
    expect(view.find('[role=alert]').exists()).toBe(true)
    await view.get('button[type=button]').trigger('click')
    await flushPromises()
    expect(view.get('[role=status]').text()).toContain('没有可用')
    expect(view.findAll(cards)).toHaveLength(0)
    expect(view.get('.confirm').attributes('disabled')).toBeDefined()
    expect(post).not.toHaveBeenCalled()
  })

  it('closes a stale dialog when changing team while the recheck is pending', async () => {
    const page = {data:{items:[],total:0,pages:1,page:1}}
    get.mockResolvedValueOnce(page)
    const view = mount(TeamKeys, {props:{team},global})
    await flushPromises()
    await view.get('button').trigger('click')
    await flushPromises()
    await view.get('#team-key-name').setValue('Demo')
    view.getComponent(Select).vm.$emit('update:modelValue', 2)
    await nextTick()
    let resolve!: (data: unknown) => void
    get.mockReturnValueOnce(new Promise(done=>{resolve = done})).mockResolvedValueOnce(page)
    const issuing = view.getComponent(dialog).props('submit')()
    await view.setProps({team:{...team,id:8}})
    resolve({data:groups})
    await expect(issuing).rejects.toMatchObject({reason:'TEAM_GROUP_DENIED'})
    expect(view.findComponent(TeamKeyCreate).exists()).toBe(false)
    expect(get.mock.calls.at(-1)?.[0]).toBe('/teams/8/api-keys')
    expect(post).not.toHaveBeenCalled()
  })
})
