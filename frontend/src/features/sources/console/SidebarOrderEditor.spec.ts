import { enableAutoUnmount, mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { VueDraggable } from 'vue-draggable-plus'
import { createI18n } from 'vue-i18n'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { CustomMenuItem, SidebarOrder } from '@/types'
import SidebarOrderEditor from './SidebarOrderEditor.vue'

vi.mock('@/stores', () => ({
  useAppStore: () => ({ cachedPublicSettings: { mcp_enabled: false, subscription_enabled: false, payment_enabled: true } }),
}))
vi.mock('@/stores/adminSettings', () => ({
  useAdminSettingsStore: () => ({ loaded: true, paymentEnabled: false, opsMonitoringEnabled: false }),
}))

enableAutoUnmount(afterEach)
const custom = (id: string, visibility: CustomMenuItem['visibility'] = 'user', label = 'Docs'): CustomMenuItem =>
  ({ id, visibility, label, url: 'https://example.org/docs', icon_svg: '', sort_order: 0 })
const action = (name: string) => `[data-test="sidebar-order-${name}"]`
const group = (name: string) => `[data-sort-section="${name}"]`
const item = (path: string) => `[data-sort-item="${path}"]`
const child = (path: string) => `[data-sort-child="${path}"]`
const legacy = ['orders', 'purchase', 'redeem', 'vouchers']

function render(props: { userOrder?: SidebarOrder; adminOrder?: SidebarOrder; customMenuItems?: CustomMenuItem[] } = {}) {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh, en } })
  const wrapper = mount(SidebarOrderEditor, {
    attachTo: document.body,
    props: { billingOrder: [...legacy], ...props },
    global: { plugins: [i18n], stubs: { Teleport: true } },
  })
  const paths = (name: string) => wrapper.get(group(name)).findAll('[data-sort-item]').map(row => row.attributes('data-sort-item'))
  return { wrapper, paths, i18n }
}

describe('SidebarOrderEditor', () => {
  it('isolates the draft, cancels drag changes and applies the legacy billing order through the user model', async () => {
    const { wrapper, paths } = render()
    await wrapper.get(action('user')).trigger('click')
    expect(paths('billing')).toEqual(['/orders', '/invoices', '/purchase', '/redeem', '/subscriptions'])
    expect(paths('personal')).toContain('/tickets')
    const list = wrapper.get(group('billing')).getComponent(VueDraggable)
    const [orders, invoices, purchase, ...tail] = list.props('modelValue')
    list.vm.$emit('update:modelValue', [purchase, orders, invoices, ...tail])
    await nextTick()
    expect(paths('billing')[0]).toBe('/purchase')
    await wrapper.get(action('cancel')).trigger('click')
    expect(wrapper.emitted('update:userOrder')).toBeUndefined()
    expect(wrapper.emitted('update:billingOrder')).toBeUndefined()
    await wrapper.get(action('user')).trigger('click')
    expect(paths('billing')[0]).toBe('/orders')
    await wrapper.get(item('/orders')).trigger('keydown', { key: 'ArrowDown' })
    await wrapper.get(item('/orders')).trigger('keydown', { key: 'ArrowDown' })
    expect(document.activeElement).toBe(wrapper.get(item('/orders')).element)
    await wrapper.get(action('apply')).trigger('click')
    const [[saved]] = wrapper.emitted<[SidebarOrder]>('update:userOrder')!
    expect(saved.items?.billing).toEqual(['/invoices', '/purchase', '/orders', '/redeem', '/subscriptions'])
    expect(saved.items?.personal).toContain('/tickets')
    expect(saved.items?.workspace).toContain('/model-plaza')
    expect(saved.items?.tools).toEqual([])
    expect(wrapper.emitted('update:billingOrder')).toEqual([[['purchase', 'orders', 'redeem', 'vouchers']]])
    expect(wrapper.emitted('update:adminOrder')).toBeUndefined()
    expect(wrapper.props('billingOrder')).toEqual(legacy)
  })

  it('moves sections and stable IDs across same-role groups by keyboard or picker, including empty groups', async () => {
    const userOrder = { items: { personal: ['/custom/B_2', '/custom/removed', '/custom/B_2'] } }
    const customMenuItems = [custom('A-1'), custom('B_2'), custom('private', 'admin'), custom(''), custom('bad?id')]
    const { wrapper, paths } = render({ userOrder, customMenuItems })
    await wrapper.get(action('user')).trigger('click')
    expect(wrapper.text()).toContain('新增的自定义链接需要先保存')
    expect(paths('more')).toEqual(['/custom/A-1'])
    expect(paths('personal')[0]).toBe('/custom/B_2')
    await wrapper.get(group('workspace')).trigger('keydown', { key: 'ArrowUp' })
    await wrapper.get(group('billing')).trigger('keydown', { key: 'ArrowDown' })
    await wrapper.get(item('/custom/B_2')).trigger('keydown', { key: 'ArrowLeft' })
    expect(paths('tools')).toEqual(['/custom/B_2'])
    expect(document.activeElement).toBe(wrapper.get(item('/custom/B_2')).element)
    await wrapper.get(`${item('/custom/A-1')} select`).setValue('tools')
    expect(paths('more')).toEqual([])
    expect(paths('tools')).toEqual(['/custom/B_2', '/custom/A-1'])
    await wrapper.get(action('apply')).trigger('click')
    const [[saved]] = wrapper.emitted<[SidebarOrder]>('update:userOrder')!
    expect(saved.sections).toEqual(['workspace', 'tools', 'personal', 'billing', 'more'])
    expect(saved.items?.tools).toEqual(['/custom/B_2', '/custom/A-1'])
    expect(Object.values(saved.items!).flat().filter(path => path.startsWith('/custom/'))).toEqual(saved.items?.tools)
    expect(userOrder.items.personal).toHaveLength(3)
    await wrapper.setProps({ userOrder: saved, customMenuItems: [custom('A-1', 'user', 'Renamed'), custom('B_2', 'admin')] })
    await wrapper.get(action('user')).trigger('click')
    expect(paths('tools')).toEqual(['/custom/A-1'])
    expect(wrapper.get(item('/custom/A-1')).text()).toContain('Renamed')
  })

  it('tracks multiple voucher links individually and projects just one legacy slot', async () => {
    const { wrapper } = render({ customMenuItems: [custom('first', 'user', '兑换码购买'), custom('second', 'user', '购买兑换码')] })
    await wrapper.get(action('user')).trigger('click')
    await wrapper.get(item('/custom/first')).trigger('keydown', { key: 'ArrowUp' })
    await wrapper.get(action('apply')).trigger('click')
    const [[saved]] = wrapper.emitted<[SidebarOrder]>('update:userOrder')!
    expect(saved.items?.billing).toEqual(['/orders', '/invoices', '/purchase', '/custom/first', '/redeem', '/custom/second', '/subscriptions'])
    expect(wrapper.emitted('update:billingOrder')).toEqual([[['orders', 'purchase', 'vouchers', 'redeem']]])
  })

  it('keeps the legacy voucher slot when a tool has a purchase-like label', async () => {
    const tool = { ...custom('tool', 'user', '兑换码购买'), url: `${window.location.origin}/studio` }
    const { wrapper, paths } = render({ customMenuItems: [tool] })
    await wrapper.get(action('user')).trigger('click')
    expect(paths('tools')).toEqual(['/custom/tool'])
    await wrapper.get(action('apply')).trigger('click')
    expect(wrapper.emitted('update:billingOrder')).toEqual([[legacy]])
  })

  it('keeps children under their parent when moving it, including the order self-link and audit siblings', async () => {
    const { wrapper, paths } = render({ customMenuItems: [custom('a'), custom('b', 'admin')] })
    await wrapper.get(action('admin')).trigger('click')
    expect(paths('adminMore')).toEqual(['/custom/b'])
    expect(wrapper.find(item('/custom/a')).exists()).toBe(false)
    expect(wrapper.get(child('/admin/orders')).text()).toContain('当前隐藏')
    expect(wrapper.get(child('/admin/orders/invoices')).text()).toContain('当前隐藏')
    expect(wrapper.get(item('/admin/tickets')).text()).toContain('工单收件箱')
    expect(wrapper.get(item('/keys')).text()).toContain('仅简单模式')
    await wrapper.get(child('/admin/orders')).trigger('keydown', { key: 'ArrowUp' })
    await wrapper.get(child('/admin/orders')).trigger('keydown', { key: 'ArrowRight' })
    await wrapper.get(child('/admin/prompt-audit')).trigger('keydown', { key: 'ArrowUp' })
    await wrapper.get(item('/admin/orders')).trigger('keydown', { key: 'ArrowLeft' })
    expect(paths('adminResources').at(-1)).toBe('/admin/orders')
    expect(wrapper.get(child('/admin/orders')).find('select').exists()).toBe(false)
    await wrapper.get(action('apply')).trigger('click')
    const [[saved]] = wrapper.emitted<[SidebarOrder]>('update:adminOrder')!
    expect(saved.children?.['/admin/orders']).toEqual(['/admin/orders', '/admin/orders/dashboard', '/admin/orders/invoices', '/admin/orders/plans'])
    expect(saved.children?.['/admin/security-audit']).toEqual(['/admin/prompt-audit', '/admin/risk-control'])
    expect(saved.children?.['/admin/affiliates']).toHaveLength(3)
    expect(saved.children?.['/admin/channels']).toHaveLength(2)
    expect(wrapper.emitted('update:userOrder')).toBeUndefined()
    expect(wrapper.emitted('update:billingOrder')).toBeUndefined()
    await wrapper.get(action('admin')).trigger('click')
    expect(wrapper.get(item('/admin/orders')).get('[data-sort-child]').attributes('data-sort-child')).toBe('/admin/orders/dashboard')
  })

  it('explains hidden and unknown flags in both languages and only resets the chosen role on apply', async () => {
    const { wrapper, paths, i18n } = render({ userOrder: { items: { tools: ['/keys'] } } })
    await wrapper.get(action('user')).trigger('click')
    expect(wrapper.get(item('/settings/mcp')).text()).toContain('当前隐藏')
    expect(wrapper.get(item('/model-plaza')).text()).toContain('按设置显示')
    expect(wrapper.get(item('/purchase')).text()).toContain('充值')
    i18n.global.locale.value = 'en'
    await nextTick()
    expect(wrapper.get(item('/settings/mcp')).text()).toContain('Currently hidden')
    expect(wrapper.get('h2').text()).toBe('Sidebar order')
    await wrapper.get(action('reset')).trigger('click')
    expect(paths('tools')).toEqual([])
    expect(wrapper.emitted('update:userOrder')).toBeUndefined()
    await wrapper.get(action('apply')).trigger('click')
    expect(wrapper.emitted('update:userOrder')).toEqual([[{}]])
    expect(wrapper.emitted('update:billingOrder')).toEqual([[['purchase', 'vouchers', 'redeem', 'orders']]])
    await wrapper.get(action('admin')).trigger('click')
    await wrapper.get(action('reset')).trigger('click')
    await wrapper.get(group('adminCore')).trigger('keydown', { key: 'ArrowDown' })
    await wrapper.get(action('apply')).trigger('click')
    const [[saved]] = wrapper.emitted<[SidebarOrder]>('update:adminOrder')!
    expect(saved.sections?.[0]).toBe('adminResources')
    expect(wrapper.emitted('update:billingOrder')).toHaveLength(1)
  })
})
