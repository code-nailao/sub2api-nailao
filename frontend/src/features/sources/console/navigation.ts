import type { CustomMenuItem, SidebarOrder } from '@/types'
import { isStudioPage, isCanvasPage } from '@/utils/studio-embed'
import { isIntelligencePage } from '@/utils/intelligence-embed'
import { isWelfareEntry } from '@/utils/welfare-embed'

const defaultBilling = ['purchase', 'vouchers', 'redeem', 'orders'] as const
type BillingSlot = typeof defaultBilling[number]

function strings(value: unknown): string[] {
  return Array.isArray(value) ? value.filter(item => typeof item === 'string') : []
}

export function billingOrder(saved?: string[]): BillingSlot[] {
  const valid = strings(saved).map(slot => slot.trim())
    .filter((slot): slot is BillingSlot => defaultBilling.some(item => item === slot))
  return [...new Set([...valid, ...defaultBilling])]
}

export function sidebarCustomItems(items: CustomMenuItem[] | undefined, role: CustomMenuItem['visibility']) {
  if (!Array.isArray(items)) return []
  return items.filter(item => item?.visibility === role && typeof item.id === 'string' &&
    /^[a-zA-Z0-9_-]{1,32}$/.test(item.id) && typeof item.label === 'string')
    .sort((a, b) => a.sort_order - b.sort_order)
}

export function isVoucherShop(item: CustomMenuItem) {
  return item.visibility === 'user' && /^(兑换码购买|购买兑换码|buy redemption codes?)/i.test(item.label.trim())
}

export function customMenuDestination(item: CustomMenuItem, origin: string) {
  if (!item.page_slug) {
    if (item.visibility === 'admin' && item.url?.split(/[?#]/, 1)[0] === origin + '/admin/home') return 'homeEditor'
    if (isStudioPage(item.url, origin)) return 'studio'
    if (isCanvasPage(item.url, origin)) return 'canvas'
    if (isIntelligencePage(item.url, origin)) return 'intelligence'
    if (isWelfareEntry(item.url)) return 'welfare'
  }
  // External shops have no fixed route. Only group an explicitly labelled purchase link.
  if (isVoucherShop(item)) return 'vouchers'
  return 'other'
}

type Link = { path: string }
type Section<T> = { name: string; items: T[] }
const pathKey = (item: Link) => item.path.split('?')[0]

export function isNavigationActive(current: string, path: string) {
  const target = path.split('?')[0]
  const page = current.replace(/\/+$/, '')
  // The order list shares its path with the group, so it never owns the other children.
  if (page === '/billing') return target === '/orders'
  return page === target || (target !== '/admin/orders' && page.startsWith(target + '/'))
}

// Consume each matching key once. The original link (including its query, icon
// and feature metadata) always comes from the caller, never the saved settings.
function take<T>(available: Map<string, T>, keys: string[]): T[] {
  const result: T[] = []
  for (const key of keys) {
    const item = available.get(key)
    if (item === undefined) continue
    available.delete(key)
    result.push(item)
  }
  return result
}

function applyOrder<T extends Link>(defaults: Section<T>[], order?: SidebarOrder, includeEmpty = false) {
  const groups = new Map(defaults.map(section => [section.name, section]))
  const sorted = [...take(groups, strings(order?.sections)), ...groups.values()]
  const available = new Map<string, T>()
  for (const { items } of defaults) {
    for (const item of items) {
      const key = pathKey(item)
      if (!available.has(key)) available.set(key, item)
    }
  }
  // Reserve all explicit moves before filling gaps, including moves into a
  // later or originally empty section. New links retain their default group.
  const sections = sorted.map(({ name }) => ({ name, items: take(available, strings(order?.items?.[name])) }))
  sections.forEach((section, index) => {
    section.items.push(...take(available, sorted[index].items.map(pathKey)))
  })
  return includeEmpty ? sections : sections.filter(section => section.items.length)
}

function groupLinks<T extends Link>(items: T[], groups: Record<string, string[]>, more: string, key: (item: T) => string) {
  const slots = new Map(Object.values(groups).flat().map(path => [path, [] as T[]]))
  const unmatched: T[] = []
  for (const item of items) {
    const bucket = slots.get(key(item)) ?? unmatched
    bucket.push(item)
  }
  const sections = Object.entries(groups).map(([name, paths]) => ({
    name, items: paths.flatMap(path => slots.get(path) ?? []),
  }))
  sections.push({ name: more, items: unmatched })
  return sections
}

/** Only reorder links that survived the native permission and feature checks. */
export function userSections<T extends Link>(
  items: T[], custom: CustomMenuItem[], origin: string, savedBilling?: string[], order?: SidebarOrder, includeEmpty = false,
) {
  const destinations = new Map(custom.map(item => [`/custom/${item.id}`, customMenuDestination(item, origin)]))
  const billing = billingOrder(savedBilling).flatMap(slot => {
    if (slot === 'orders') return ['/orders', '/invoices']
    return slot === 'vouchers' ? slot : `/${slot}`
  })
  const defaults = groupLinks(items, {
    workspace: ['/dashboard', '/teams', '/keys', '/usage', '/settings/mcp', '/model-plaza', '/monitor', 'intelligence'],
    tools: ['studio', 'canvas'],
    billing: [...billing, '/subscriptions'],
    personal: ['welfare', '/affiliate', '/profile', '/tickets'],
  }, 'more', item => destinations.get(pathKey(item)) ?? pathKey(item))
  const ranked = withNewLinks(order, 'workspace', '/dashboard', ['/teams'])
  return applyOrder(defaults, withNewLinks(ranked, 'billing', '/orders', ['/invoices']), includeEmpty)
}

// Keep older fully ranked menus useful without moving explicitly placed links.
function withNewLinks(order: SidebarOrder | undefined, section: string, anchor: string, links: string[]) {
  const ranked = strings(order?.items?.[section])
  const index = ranked.indexOf(anchor)
  if (index < 0) return order
  const placed = new Set(Object.values(order?.items ?? {}).flatMap(strings))
  const missing = links.filter(link => !placed.has(link))
  if (!missing.length) return order
  ranked.splice(index + 1, 0, ...missing)
  return { ...order, items: { ...order?.items, [section]: ranked } }
}

export function formatHeaderMoney(value: number) {
  return Number.isFinite(value) ? `$${value.toFixed(2)}` : '$0.00'
}

const adminOrder = {
  adminCore: ['/admin/dashboard', '/admin/users', '/admin/teams', '/admin/groups', '/admin/accounts', '/admin/usage', '/admin/tickets', '/keys', '/model-plaza', '/monitor', '/admin/channels/monitor', '/settings/mcp', '/admin/settings'],
  adminResources: ['/admin/upstream-balances', '/admin/upstream-monitor', '/admin/channels', '/admin/ops', '/admin/connections', '/admin/image-tasks', '/admin/proxies'],
  adminBusiness: ['/admin/orders', '/admin/redeem', '/admin/promo-codes', '/admin/subscriptions', '/admin/affiliates'],
  adminSystem: ['/admin/security-audit', '/admin/audit-logs', '/admin/announcements', '/admin/plugins'],
}

// Group only the links left after permission filtering and the existing order editor.
// A moved link keeps its position and never creates another navigable parent.
const subheadings: Record<string, string> = {
  '/admin/upstream-monitor': 'nav.moduleGroups.accounts',
  '/admin/upstream-balances': 'nav.moduleGroups.accounts',
  '/admin/channels': 'nav.moduleGroups.channels',
  '/admin/ops': 'nav.moduleGroups.diagnostics',
  '/admin/connections': 'nav.moduleGroups.diagnostics',
  '/admin/image-tasks': 'nav.moduleGroups.diagnostics',
  '/admin/proxies': 'nav.moduleGroups.infrastructure',
  '/admin/orders': 'nav.moduleGroups.payments',
  '/admin/redeem': 'nav.moduleGroups.marketing',
  '/admin/promo-codes': 'nav.moduleGroups.marketing',
  '/admin/subscriptions': 'nav.moduleGroups.marketing',
  '/admin/affiliates': 'nav.affiliateManagement',
  '/admin/security-audit': 'nav.securityAudit',
  '/admin/audit-logs': 'nav.securityAudit',
  '/admin/announcements': 'nav.moduleGroups.governance',
  '/admin/plugins': 'nav.moduleGroups.governance',
}

export function moduleLinks<T extends Link & { label: string; children?: T[] }>(groups: Section<T>[], personal = false) {
  let previous = ''
  return groups.flatMap(group => group.items.flatMap(item => {
    const titleKey = (!personal && subheadings[pathKey(item)]) || `nav.sections.${group.name}`
    return (item.children ?? [item]).map(link => {
      const heading = previous !== titleKey ? titleKey : undefined
      previous = titleKey
      return { ...link, heading, section: group.name, titleKey, parentLabel: item.children ? item.label : undefined }
    })
  }))
}

export function adminSections<T extends Link & { children?: Link[] }>(visible: T[], order?: SidebarOrder, includeEmpty = false) {
  const items = visible.map(item => {
    if (!item.children) return item
    // Each parent owns its own key space. /admin/orders is also one of its children.
    const children = new Map(item.children.map(child => [pathKey(child), child]))
    const first = take(children, strings(order?.children?.[pathKey(item)]))
    return { ...item, children: [...first, ...children.values()] }
  })
  const core = withNewLinks(order, 'adminCore', '/admin/users', ['/admin/teams'])
  const ranked = withNewLinks(core, 'adminResources', '/admin/ops', ['/admin/connections'])
  return applyOrder(groupLinks(items, adminOrder, 'adminMore', pathKey), ranked, includeEmpty)
}
