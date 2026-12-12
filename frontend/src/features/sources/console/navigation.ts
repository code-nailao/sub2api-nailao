import type { CustomMenuItem } from '@/types'
import { isStudioPage, isCanvasPage } from '@/utils/studio-embed'
import { isIntelligencePage } from '@/utils/intelligence-embed'
import { isWelfareEntry } from '@/utils/welfare-embed'

const defaultBilling = ['purchase', 'vouchers', 'redeem', 'orders'] as const
type BillingSlot = typeof defaultBilling[number]

export function billingOrder(saved?: string[]): BillingSlot[] {
  const valid = (saved ?? []).filter((slot): slot is BillingSlot => defaultBilling.some(item => item === slot))
  return [...new Set([...valid, ...defaultBilling])]
}

const sections = {
  workspace: ['/dashboard', '/keys', '/usage', '/settings/mcp', '/model-plaza', '/monitor', 'intelligence'],
  tools: ['studio', 'canvas'],
  billing: [] as string[],
  personal: ['welfare', '/affiliate', '/profile'],
  more: [],
}

export function isVoucherShop(item: CustomMenuItem) {
  return item.visibility === 'user' && /^(兑换码购买|购买兑换码|buy redemption codes?)/i.test(item.label.trim())
}

function destination(item: CustomMenuItem, origin: string) {
  if (!item.page_slug) {
    if (isStudioPage(item.url, origin)) return 'studio'
    if (isCanvasPage(item.url, origin)) return 'canvas'
    if (isIntelligencePage(item.url, origin)) return 'intelligence'
    if (isWelfareEntry(item.url)) return 'welfare'
  }
  // External shops have no fixed route. Only group an explicitly labelled purchase link.
  if (isVoucherShop(item)) return 'vouchers'
  return 'other'
}

/** Group only the links that survived the native permission and feature checks. */
export function userSections<T extends { path: string }>(items: T[], custom: CustomMenuItem[], origin: string, savedOrder?: string[]) {
  const destinations = new Map(custom.map(item => [`/custom/${item.id}`, destination(item, origin)]))
  const ranked = items.map(item => ({ item, key: destinations.get(item.path) ?? item.path.split('?')[0] }))
  const billing = billingOrder(savedOrder).map(slot => slot === 'vouchers' ? slot : `/${slot}`)
  const ordered = { ...sections, billing: [...billing, '/subscriptions'] }
  const known = Object.values(ordered).flat()
  return Object.entries(ordered).map(([name, order]) => ({
    name,
    items: (name === 'more'
      ? ranked.filter(({ key }) => !known.includes(key))
      : order.flatMap(route => ranked.filter(({ key }) => route === key))
    ).map(({ item }) => item),
  })).filter(section => section.items.length)
}

export function formatHeaderMoney(value: number) {
  return Number.isFinite(value) ? `$${value.toFixed(2)}` : '$0.00'
}

// Only order entries supplied by the role and feature filters. New routes stay discoverable.
const adminOrder = {
  adminCore: ['/admin/dashboard', '/admin/ops', '/admin/users', '/admin/groups', '/admin/accounts', '/admin/usage', '/keys', '/settings/mcp', '/admin/settings'],
  adminResources: ['/admin/channels', '/admin/upstream-balances', '/admin/image-tasks', '/admin/proxies'],
  adminBusiness: ['/admin/orders', '/admin/redeem', '/admin/promo-codes', '/admin/subscriptions', '/admin/affiliates', '/admin/announcements'],
  adminSystem: ['/admin/security-audit', '/admin/audit-logs', '/admin/plugins'],
}

export function adminSections<T extends { path: string }>(visible: T[]) {
  const known = new Set(Object.values(adminOrder).flat())
  const sections = Object.entries(adminOrder).map(([name, paths]) => ({
    name, items: paths.flatMap(path => visible.filter(item => item.path === path)),
  }))
  sections.push({ name: 'adminMore', items: visible.filter(item => !known.has(item.path)) })
  return sections.filter(section => section.items.length > 0)
}
