import { reactive, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createMemoryHistory, createRouter } from 'vue-router'
import AdminRequesterCard from './AdminRequesterCard.vue'
import AdminRequesterCell from './AdminRequesterCell.vue'

const { profile, spend, copy } = vi.hoisted(() => ({ profile: vi.fn(), spend: vi.fn(), copy: vi.fn() }))
const auth = reactive({ isAdmin: true })
vi.mock('@/stores/auth', () => ({ useAuthStore: () => auth }))
vi.mock('@/api/admin/users', () => ({ getById: profile }))
vi.mock('@/api/admin/dashboard', () => ({ getBatchUserCumulativeSpend: spend }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copied: ref(false), copyToClipboard: copy }) }))

const requester = { username: 'Sample', email: 'sample@example.invalid' }
const user = { ...requester, id: 7, total_recharged: 0 }
const summary = { as_of: new Date(0).toISOString(), cumulative_actual_cost: { [user.id]: 0.001 } }

function setup() {
  const i18n = createI18n({ legacy: false, locale: 'zh' })
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/admin/users', component: { template: '<div />' } }]
  })
  return { i18n, global: { plugins: [router, i18n] } }
}

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  auth.isAdmin = true
  profile.mockResolvedValue(user)
  spend.mockResolvedValue(summary)
})

describe('shared administrator requester information', () => {
  it('keeps the account link, selectable email and copy control independent of a clickable row', async () => {
    const { global } = setup()
    const openRow = vi.fn()
    const row = mount({
      components: { AdminRequesterCell },
      setup: () => ({ openRow, requester, userId: user.id }),
      template: `<table><tbody><tr @click="openRow"><td>
        <AdminRequesterCell :user-id="userId" :requester="requester" />
      </td></tr></tbody></table>`
    }, { global })
    const link = row.get('a')
    expect(link.attributes()).toMatchObject({
      href: '/admin/users?user_id=7', target: '_blank', rel: 'noopener noreferrer'
    })
    expect(link.text()).toContain(requester.username)
    expect(link.text()).toContain('#7')
    await link.trigger('click')
    await row.get('.requester-email bdi').trigger('click')
    await row.get('button').trigger('click')
    expect(openRow).not.toHaveBeenCalled()
    expect(copy).toHaveBeenCalledWith(requester.email, '邮箱已复制')
    await row.get('.ticket-requester-cell').trigger('click')
    expect(openRow).toHaveBeenCalledOnce()
    expect(profile).not.toHaveBeenCalled()
    expect(spend).not.toHaveBeenCalled()
  })

  it('labels the registered email in compact mode and switches languages without reloading', async () => {
    const { i18n, global } = setup()
    const email = 'long-'.repeat(10) + 'sample@example.invalid'
    profile.mockResolvedValueOnce({ ...user, email })
    const card = mount(AdminRequesterCard, { props: { userId: user.id, title: '申请人', compact: true }, global })
    await flushPromises()
    expect(card.classes()).toContain('requester-compact')
    expect(card.get('h2').text()).toBe('申请人')
    expect(card.attributes('aria-label')).toBe('申请人')
    expect(card.find('.requester-avatar').exists()).toBe(false)
    expect(card.get('.requester-email-label').text()).toBe('注册邮箱')
    expect(card.get('.requester-email-label').classes()).not.toContain('sr-only')
    expect(card.get('.requester-email bdi').text()).toBe(email)
    expect(card.get('a').text()).toBe('用户管理')
    expect(card.get('a').attributes()).toMatchObject({
      href: '/admin/users?user_id=7', target: '_blank', rel: 'noopener noreferrer'
    })
    expect(card.findAll('dt').map(node => node.text())).toEqual(['累计充值', '累计实际消费'])
    expect(card.findAll('dd').map(node => node.text())).toEqual(['$0.00', '<$0.01'])
    i18n.global.locale.value = 'en'
    await card.setProps({ title: undefined })
    expect(card.get('h2').text()).toBe('Requester')
    expect(card.get('a').text()).toBe('Manage user')
    expect(card.get('.requester-email-label').text()).toBe('Account email')
    await card.get('button[aria-label="Copy email"]').trigger('click')
    expect(copy).toHaveBeenCalledWith(email, 'Email copied')
    await card.setProps({ compact: false })
    expect(card.get('.requester-email-label').classes()).toContain('sr-only')
    expect(card.find('.requester-avatar').exists()).toBe(true)
    expect(profile).toHaveBeenCalledOnce()
    expect(spend).toHaveBeenCalledOnce()
  })

  it('does not expose list data or start reads without administrator access', async () => {
    auth.isAdmin = false
    const { global } = setup()
    const cell = mount(AdminRequesterCell, { props: { userId: user.id, requester }, global })
    const card = mount(AdminRequesterCard, { props: { userId: user.id }, global })
    expect(cell.text()).toBe('')
    expect(card.text()).toBe('')
    expect(cell.find('a, button, bdi').exists()).toBe(false)
    expect(card.find('section, a, button, bdi').exists()).toBe(false)
    expect(profile).not.toHaveBeenCalled()
    expect(spend).not.toHaveBeenCalled()
  })

  it('skips invalid IDs and immediately clears the previous account when the detail is reused', async () => {
    const { global } = setup()
    const card = mount(AdminRequesterCard, { props: { userId: user.id, compact: true }, global })
    await flushPromises()
    expect(card.text()).toContain(user.email)
    for (const userId of [undefined, 0, -1, 1.5, Number.MAX_SAFE_INTEGER + 1]) {
      await card.setProps({ userId })
      expect(card.find('a, button').exists()).toBe(false)
      expect(card.text()).not.toContain(user.email)
      expect(card.text()).not.toContain('$')
    }
    expect(profile).toHaveBeenCalledOnce()
    expect(spend).toHaveBeenCalledOnce()
  })

  it('aborts both pending reads on a change of ID or revocation of administrator access', async () => {
    const { global } = setup()
    profile.mockReturnValue(new Promise(() => {}))
    spend.mockReturnValue(new Promise(() => {}))
    const card = mount(AdminRequesterCard, { props: { userId: user.id, compact: true }, global })
    await card.setProps({ userId: user.id + 1 })
    expect(profile.mock.calls[0][2].aborted).toBe(true)
    expect(spend.mock.calls[0][1].aborted).toBe(true)
    expect(card.get('a').attributes('href')).toBe('/admin/users?user_id=8')
    auth.isAdmin = false
    await flushPromises()
    expect(profile.mock.calls[1][2].aborted).toBe(true)
    expect(spend.mock.calls[1][1].aborted).toBe(true)
    expect(card.text()).toBe('')
    expect(card.find('section, a, button, bdi').exists()).toBe(false)
  })
})
