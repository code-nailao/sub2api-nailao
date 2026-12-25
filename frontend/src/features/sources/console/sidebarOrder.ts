import type { CustomMenuItem, SidebarOrder } from '@/types'
import type { RegisteredFeatureFlag } from '@/utils/featureFlags'
import { adminSections, billingOrder, customMenuDestination, sidebarCustomItems, userSections } from './navigation'

export type SidebarRole = CustomMenuItem['visibility']
export type SidebarEntry = {
  path: string
  label: string
  flag?: RegisteredFeatureFlag | 'adminPayment' | 'ops'
  simpleOnly?: boolean
  children?: SidebarEntry[]
}

// The editor includes conditional links so disabling a feature never discards its position.
// These descriptors have no icons, navigation actions or authority to show a link at runtime.
const userEntries: SidebarEntry[] = [
  { path: '/dashboard', label: 'nav.dashboard' },
  { path: '/teams', label: 'nav.teams' },
  { path: '/keys', label: 'nav.apiKeys' },
  { path: '/usage', label: 'nav.usage' },
  { path: '/settings/mcp', label: 'mcp.title', flag: 'mcp' },
  { path: '/model-plaza', label: 'nav.modelPlaza', flag: 'modelPlaza' },
  { path: '/monitor', label: 'nav.channelStatus', flag: 'channelMonitor' },
  { path: '/purchase', label: 'nav.buySubscription', flag: 'payment' },
  { path: '/redeem', label: 'nav.redeem' },
  { path: '/orders', label: 'nav.myOrders', flag: 'payment' },
  { path: '/invoices', label: 'nav.myInvoices', flag: 'payment' },
  { path: '/subscriptions', label: 'nav.mySubscriptions', flag: 'subscription' },
  { path: '/affiliate', label: 'nav.affiliate', flag: 'affiliate' },
  { path: '/profile', label: 'nav.profile' },
  { path: '/tickets', label: 'nav.myTickets' },
]

const adminEntries: SidebarEntry[] = [
  { path: '/admin/dashboard', label: 'nav.dashboard' },
  { path: '/admin/ops', label: 'nav.ops', flag: 'ops' },
  { path: '/admin/users', label: 'nav.users' },
  { path: '/admin/teams', label: 'nav.adminTeams' },
  { path: '/admin/groups', label: 'nav.groups' },
  { path: '/admin/accounts', label: 'nav.accounts' },
  { path: '/admin/usage', label: 'nav.usage' },
  { path: '/admin/connections', label: 'nav.requestDiagnostics' },
  { path: '/keys', label: 'nav.apiKeys', simpleOnly: true },
  { path: '/settings/mcp', label: 'mcp.title', flag: 'mcp', simpleOnly: true },
  { path: '/admin/settings', label: 'nav.settings' },
  { path: '/admin/channels', label: 'nav.channelManagement', children: [
    { path: '/admin/channels/pricing', label: 'nav.channelPricing' },
    { path: '/admin/channels/monitor', label: 'nav.channelMonitor', flag: 'channelMonitor' },
  ] },
  { path: '/admin/upstream-balances', label: 'nav.upstreamBalances' },
  { path: '/admin/upstream-monitor', label: 'nav.accountOperations' },
  { path: '/admin/image-tasks', label: 'nav.imageTaskReview' },
  { path: '/admin/proxies', label: 'nav.proxies' },
  { path: '/admin/orders', label: 'nav.orderManagement', flag: 'adminPayment', children: [
    { path: '/admin/orders/dashboard', label: 'nav.paymentDashboard' },
    { path: '/admin/orders', label: 'nav.orderManagement' },
    { path: '/admin/orders/invoices', label: 'nav.invoiceManagement' },
    { path: '/admin/orders/plans', label: 'nav.paymentPlans' },
  ] },
  { path: '/admin/tickets', label: 'nav.ticketInbox' },
  { path: '/admin/redeem', label: 'nav.redeemCodes' },
  { path: '/admin/promo-codes', label: 'nav.promoCodes' },
  { path: '/admin/subscriptions', label: 'nav.subscriptions', flag: 'subscription' },
  { path: '/admin/affiliates', label: 'nav.affiliateManagement', flag: 'affiliate', children: [
    { path: '/admin/affiliates/invites', label: 'nav.affiliateInviteRecords' },
    { path: '/admin/affiliates/rebates', label: 'nav.affiliateRebateRecords' },
    { path: '/admin/affiliates/transfers', label: 'nav.affiliateTransferRecords' },
  ] },
  { path: '/admin/announcements', label: 'nav.announcements' },
  { path: '/admin/security-audit', label: 'nav.securityAudit', flag: 'riskControl', children: [
    { path: '/admin/risk-control', label: 'nav.contentModeration' },
    { path: '/admin/prompt-audit', label: 'nav.promptAudit' },
  ] },
  { path: '/admin/audit-logs', label: 'nav.auditLogs' },
  { path: '/admin/plugins', label: 'nav.plugins', flag: 'pluginManagement' },
]

export type SidebarDraft = { name: string; items: SidebarEntry[] }[]

export function sidebarDraft(
  role: SidebarRole, customItems: CustomMenuItem[] | undefined, origin: string, order?: SidebarOrder, billing?: string[],
): SidebarDraft {
  const custom = sidebarCustomItems(customItems, role)
  const links = custom.map(({ id, label }) => ({ path: `/custom/${id}`, label }))
  return role === 'user'
    ? userSections<SidebarEntry>([...userEntries, ...links], custom, origin, billing, order, true)
    : adminSections<SidebarEntry>([...adminEntries, ...links], order, true)
}

export function serializeSidebar(draft: SidebarDraft): SidebarOrder {
  const items: Record<string, string[]> = {}
  const children: Record<string, string[]> = {}
  for (const group of draft) {
    items[group.name] = group.items.map(item => item.path)
    for (const item of group.items) {
      if (item.children) children[item.path] = item.children.map(child => child.path)
    }
  }
  return { sections: draft.map(group => group.name), items, children }
}

// Legacy clients have a single slot for all voucher shops. Keep the old slot in
// place when no shop exists, even when other billing links change positions.
export function projectBillingOrder(
  draft: SidebarDraft, custom: CustomMenuItem[] | undefined, origin: string, previous?: string[],
) {
  const slots = new Map([['/purchase', 'purchase'], ['/redeem', 'redeem'], ['/orders', 'orders']])
  for (const item of sidebarCustomItems(custom, 'user')) {
    if (customMenuDestination(item, origin) === 'vouchers') slots.set(`/custom/${item.id}`, 'vouchers')
  }
  const present = new Set<string>()
  for (const group of draft) {
    for (const item of group.items) {
      const slot = slots.get(item.path)
      if (slot) present.add(slot)
    }
  }
  const sorted = [...present]
  let index = 0
  return billingOrder(previous).map(slot => present.has(slot) ? sorted[index++] : slot)
}
