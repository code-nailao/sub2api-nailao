<template>
  <aside
    ref="sidebarRef"
    id="console-sidebar"
    class="sidebar focus:!outline-none"
    tabindex="-1"
    :inert="(!desktop && !mobileOpen) || undefined"
    @keydown.esc="onSidebarEscape"
    :class="[
      sidebarCollapsed ? 'w-[72px]' : 'w-64',
      { '-translate-x-full lg:translate-x-0': !mobileOpen }
    ]"
  >
    <!-- Logo/Brand -->
    <div class="sidebar-header" :class="{ 'sidebar-header-collapsed': sidebarCollapsed }">
      <!-- Custom Logo or Default Logo -->
      <router-link
        :to="homePath"
        class="sidebar-logo flex h-9 w-9 items-center justify-center overflow-hidden rounded-xl shadow-glow transition-opacity hover:opacity-80"
        @click="handleMenuItemClick(homePath)"
      >
        <img v-if="settingsLoaded" :src="siteLogo || '/logo.svg'" alt="Logo" class="h-full w-full object-contain" />
      </router-link>
      <div class="sidebar-brand" :class="{ 'sidebar-brand-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">
        <router-link
          :to="homePath"
          class="sidebar-brand-title text-lg font-semibold text-gray-900 transition-colors hover:text-primary-600 dark:text-white dark:hover:text-primary-400"
          @click="handleMenuItemClick(homePath)"
        >
          {{ siteName }}
        </router-link>
        <!-- Version Badge -->
        <VersionBadge v-if="isAdmin" :version="siteVersion" />
      </div>
    </div>

    <div v-if="isAdmin || !appStore.backendModeEnabled" class="console-top" :class="{ 'console-top-compact': sidebarCollapsed }">
      <ConsoleSearch :sections="searchSections" :collapsed="sidebarCollapsed" @navigate="navigateFromSearch" />
      <AdminSidebarMetrics
        v-if="showAdminMetrics && authStore.user"
        :key="authStore.user.id"
        :user-id="authStore.user.id"
        @navigate="handleMenuItemClick"
      />
      <SidebarBalance
        v-if="!isAdmin && !sidebarCollapsed && (desktop || mobileOpen) && authStore.user"
        :user-id="authStore.user.id"
        :balance="Number(authStore.user.balance || 0)"
        :frozen="Number(authStore.user.frozen_balance || 0)"
        :orders="userNavItems.some(item => item.path === '/orders')"
        :usage="userNavItems.some(item => item.path === '/usage')"
        :recharge="userNavItems.some(item => item.path === '/purchase') && !appStore.cachedPublicSettings?.payment_balance_disabled"
        @navigate="handleMenuItemClick"
      />
    </div>

    <!-- Navigation -->
    <nav ref="sidebarNavRef" class="sidebar-nav scrollbar-hide">
      <div v-for="section in sections" :key="section.name" class="console-section" :data-section="section.name">
        <h2 v-if="!sidebarCollapsed" class="console-section-title">{{ t(`nav.sections.${section.name}`) }}</h2>
        <template v-for="item in section.items" :key="item.path">
          <!-- Collapsible group (has children) -->
          <template v-if="item.children?.length">
            <button
              type="button"
              class="sidebar-link mb-1 w-full"
              :class="{
                'sidebar-link-active': isGroupActive(item) && (sidebarCollapsed || !isGroupExpanded(item)),
                'sidebar-link-collapsed': sidebarCollapsed
              }"
              :title="sidebarCollapsed ? item.label : undefined"
              :aria-expanded="!sidebarCollapsed && isGroupExpanded(item)"
              :aria-label="item.label"
              @click="handleGroupClick(item, $event)"
            >
              <component :is="item.icon" class="h-5 w-5 flex-shrink-0" />
              <span
                class="sidebar-label sidebar-label-flex"
                :class="{ 'sidebar-label-collapsed': sidebarCollapsed }"
                :aria-hidden="sidebarCollapsed ? 'true' : 'false'"
              >
                <span class="min-w-0 truncate">{{ item.label }}</span>
                <ChevronDownIcon
                  class="h-4 w-4 flex-shrink-0 transition-transform duration-200"
                  :class="isGroupExpanded(item) ? 'rotate-180' : ''"
                />
              </span>
            </button>
            <Transition name="module" @after-enter="revealActiveLink">
              <div v-if="!sidebarCollapsed && isGroupExpanded(item)" class="admin-children" :data-module="item.section">
                <div class="module-links">
                  <template v-for="child in item.children" :key="child.path">
                    <h3 v-if="child.heading" class="module-title">{{ t(child.heading) }}</h3>
                    <router-link
                      :to="child.path"
                      :aria-label="child.label"
                      :data-personal-section="item.section === 'adminPersonal' ? child.section : undefined"
                      :aria-current="isNavigationActive(route.path, child.path) ? 'page' : undefined"
                      :data-tour="child.path === '/keys' ? 'sidebar-my-keys' : undefined"
                      :id="tourId(child.path)"
                      class="sidebar-link"
                      :class="{ 'sidebar-link-active': isNavigationActive(route.path, child.path) }"
                      @click="handleMenuItemClick(child.path)"
                    >
                      <span v-if="child.iconSvg" class="size-4 shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(child.iconSvg)"></span>
                      <component v-else-if="child.icon" :is="child.icon" class="size-4! shrink-0" />
                      <Icon v-else name="link" size="sm" />
                      <span class="truncate">{{ child.label }}</span>
                    </router-link>
                  </template>
                </div>
              </div>
            </Transition>
          </template>
          <!-- Normal item (no children) -->
          <router-link
            v-else
            :to="item.path"
            :aria-label="item.label"
            :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
            class="sidebar-link mb-1"
            :class="{ 'sidebar-link-active': isNavigationActive(route.path, item.path), 'sidebar-link-collapsed': sidebarCollapsed }"
            :title="sidebarCollapsed ? item.label : undefined"
            :id="tourId(item.path)"
            @click="handleMenuItemClick(item.path)"
          >
            <span v-if="item.iconSvg" class="h-5 w-5 flex-shrink-0 sidebar-svg-icon" v-html="sanitizeSvg(item.iconSvg)"></span>
            <component v-else-if="item.icon" :is="item.icon" class="h-5 w-5 flex-shrink-0" />
            <Icon v-else name="link" size="md" />
            <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }" :aria-hidden="sidebarCollapsed ? 'true' : 'false'">{{ item.label }}</span>
          </router-link>
        </template>
        <a
          v-if="isAdmin && section === sections[0] && privateConsoleLink"
          :href="privateConsoleLink"
          target="_blank"
          rel="noopener noreferrer"
          referrerpolicy="no-referrer"
          class="sidebar-link mb-1"
          :class="{ 'sidebar-link-collapsed': sidebarCollapsed }"
          :aria-label="t('nav.privateConsole')"
          :title="sidebarCollapsed ? t('nav.privateConsole') : undefined"
          @click="closeMobile"
        >
          <Icon name="externalLink" size="md" aria-hidden="true" />
          <span class="sidebar-label" :class="{ 'sidebar-label-collapsed': sidebarCollapsed }">{{ t('nav.privateConsole') }}</span>
        </a>
      </div>
    </nav>

    <div
      class="sidebar-tools mt-auto flex items-center gap-2 border-t border-gray-100 p-3 dark:border-dark-800"
      :class="{ 'flex-col': sidebarCollapsed }"
    >
      <!-- The same account menu is mounted in both the desktop rail and the mobile drawer. -->
      <div id="console-account-slot" class="min-w-0 empty:hidden"></div>
      <button
        type="button"
        class="sidebar-link"
        :class="{ 'ml-auto': !sidebarCollapsed }"
        :aria-label="sidebarActionLabel"
        :title="sidebarActionLabel"
        @click="toggleSidebar"
      >
        <ChevronDoubleRightIcon v-if="sidebarCollapsed" class="h-5 w-5" aria-hidden="true" />
        <ChevronDoubleLeftIcon v-else class="h-5 w-5" aria-hidden="true" />
      </button>
    </div>
  </aside>

  <!-- Mobile Overlay -->
  <transition name="fade">
    <div
      v-if="mobileOpen"
      class="fixed inset-0 z-[39] bg-black/50 lg:hidden"
      @click="closeMobile"
    ></div>
  </transition>
</template>

<script setup lang="ts">
import { computed, h, inject, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import UIcon from '@nuxt/ui/components/Icon.vue'
import { useMediaQuery } from '@vueuse/core'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAdminSettingsStore, useAppStore, useAuthStore, useOnboardingStore } from '@/stores'
import { settingsReaderKey } from '@/features/sources/console/settingsRead'
import { useSupportModes } from '@/features/sources/console/supportModes'
import { useTeams } from '@/features/sources/teams/state'
import ConsoleSearch from '@/features/sources/console/ConsoleSearch.vue'
import { usePrivateConsoleLink } from '@/features/sources/console/usePrivateConsoleLink'
import SidebarBalance from '@/features/sources/console/SidebarBalance.vue'
import AdminSidebarMetrics from '@/features/sources/console/AdminSidebarMetrics.vue'
import type { CustomMenuItem } from '@/types'
import {
  BatchImageIcon, BellIcon, CanvasIcon, ChannelIcon, ChevronDoubleLeftIcon, ChevronDoubleRightIcon,
  ChevronDownIcon, FolderIcon, IntelligenceIcon, OrderIcon, OrderListIcon, PlazaTagIcon, RechargeSubscriptionIcon,
  SignalIcon, StudioIcon, TicketIcon, UsersIcon, VoucherShopIcon, WelfareIcon, consoleIcon,
} from '@/features/sources/console/sidebarIcons'
import { adminSections, moduleLinks, customMenuDestination, isNavigationActive, sidebarCustomItems, userSections } from '@/features/sources/console/navigation'
import VersionBadge from '@/components/common/VersionBadge.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeSvg } from '@/utils/sanitize'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, makeSidebarFlag } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'

interface NavItem {
  path: string
  label: string
  icon: unknown
  parentLabel?: string
  heading?: string
  titleKey?: string
  section?: string
  iconSvg?: string
  hideInSimpleMode?: boolean
  children?: NavItem[]
  /**
   * When true, the parent item only toggles the expand/collapse state and
   * does NOT navigate to its `path`. The `path` is purely a stable key.
   */
  expandOnly?: boolean
  /**
   * 可选的功能开关 getter。返回 false 时菜单项被隐藏；返回 undefined/true 时显示。
   * 宽容策略（undefined → 显示）避免 public settings 未加载完成时菜单闪烁消失。
   * Getter 里访问的 reactive 来源（store / composable）会被 computed 自动追踪，
   * 开关切换时菜单自动更新。
   */
  featureFlag?: () => boolean | undefined
}

// applyFeatureFlags 递归过滤掉 featureFlag() === false 的节点（含子节点）。
// 使用 `!== false` 宽容语义：undefined（设置未加载）或 true 都视为显示。
function applyFeatureFlags(items: NavItem[]): NavItem[] {
  const out: NavItem[] = []
  for (const item of items) {
    if (item.featureFlag && item.featureFlag() === false) continue
    if (item.children) {
      out.push({ ...item, children: applyFeatureFlags(item.children) })
    } else {
      out.push(item)
    }
  }
  return out
}

const { t } = useI18n()

const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const teamDirectory = useTeams(authStore)
const onboardingStore = useOnboardingStore()
const adminSettingsStore = useAdminSettingsStore()

const desktop = useMediaQuery('(min-width: 1024px)')
// A collapsed desktop rail must never turn the mobile drawer into an icon strip.
const sidebarCollapsed = computed(() => desktop.value && appStore.sidebarCollapsed)
const sidebarActionLabel = computed(() => desktop.value ? t(sidebarCollapsed.value ? 'nav.expand' : 'nav.collapse') : t('common.close'))
const mobileOpen = computed(() => appStore.mobileOpen)
watch(desktop, isDesktop => {
  if (isDesktop && mobileOpen.value) closeMobile()
})
const isAdmin = computed(() => authStore.isAdmin)
const privateConsoleLink = usePrivateConsoleLink()
const sidebarRef = ref<HTMLElement | null>(null)
const sidebarNavRef = ref<HTMLElement | null>(null)
const showAdminMetrics = computed(() => isAdmin.value && !sidebarCollapsed.value && (desktop.value || mobileOpen.value))

const homePath = computed(() => (isAdmin.value ? '/admin/dashboard' : '/dashboard'))

// Per-group expand/collapse overrides. A group with no entry follows the
// automatic behavior (expanded while the active route is one of its children);
// a chevron click records the user's choice, which wins over the automatic
// state so an active group can still be collapsed manually.
const groupExpandOverrides = ref<Map<string, boolean>>(new Map())

// Site settings from appStore (cached, no flicker)
const siteName = computed(() => appStore.siteName)
const siteLogo = computed(() => sanitizeUrl(appStore.siteLogo || '', { allowRelative: true, allowDataUrl: true }))
const siteVersion = computed(() => appStore.siteVersion)
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)

// Use local Lucide icons for new destinations without existing console artwork.
function navIcon(name: string) {
  return { render: () => h(UIcon, { name, 'aria-hidden': 'true', class: 'su-nav-icon' }) }
}

const DashboardIcon = consoleIcon('grid')
const TeamIcon = navIcon('i-lucide-users-round')
const KeyIcon = consoleIcon('key')
const ChartIcon = consoleIcon('chart')
const GiftIcon = consoleIcon('gift')
const UserIcon = consoleIcon('user')
const CreditCardIcon = consoleIcon('creditCard')
const GlobeIcon = consoleIcon('globe')
const ServerIcon = consoleIcon('server')
const PluginIcon = consoleIcon('cube')
const CogIcon = consoleIcon('cog')
const ShieldIcon = consoleIcon('shield')
const InvoiceIcon = navIcon('i-lucide-receipt-text')
const SupportIcon = navIcon('i-lucide-messages-square')
const InvoiceManagementIcon = navIcon('i-lucide-file-check-2')
const TicketInboxIcon = navIcon('i-lucide-message-circle')
const moduleIcons: Record<string, unknown> = {
  adminResources: navIcon('i-lucide-gauge'),
  adminBusiness: navIcon('i-lucide-landmark'),
  adminSystem: ShieldIcon,
  adminPersonal: navIcon('i-lucide-user-round-cog'),
}
const MCPIcon = {
  render: () => h(Icon, { name: 'mcp' })
}

const customIcons = {
  studio: StudioIcon,
  canvas: CanvasIcon,
  intelligence: IntelligenceIcon,
  homeEditor: consoleIcon('home'),
  welfare: WelfareIcon,
  vouchers: VoucherShopIcon,
  other: null,
}

function customLink(item: CustomMenuItem): NavItem {
  const iconSvg = item.icon_svg?.trim()
  return {
    path: `/custom/${item.id}`,
    label: item.label,
    iconSvg,
    icon: iconSvg ? null : customIcons[customMenuDestination(item, window.location.origin)],
  }
}

// Public-settings flags go through the registry in utils/featureFlags.ts,
// which handles the opt-in vs opt-out fallback when settings haven't loaded
// yet. Admin-only flags (not in public settings) stay inline below.
const flagChannelMonitor = makeSidebarFlag(FeatureFlags.channelMonitor)
const { invoiceMode, ticketMode } = useSupportModes()
const flagPayment = makeSidebarFlag(FeatureFlags.payment)
const flagModelPlaza = makeSidebarFlag(FeatureFlags.modelPlaza)
const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)

// 购买入口文案随站点计费模式切换：仅充值 → 「充值」，仅订阅 → 「订阅」，否则「充值/订阅」。
const purchaseNavLabel = computed(() => {
  switch (resolveSiteBillingMode(appStore.cachedPublicSettings)) {
    case 'recharge_only':
      return t('nav.recharge')
    case 'subscription_only':
      return t('nav.subscribe')
    default:
      return t('nav.buySubscription')
  }
})
const flagAffiliate = makeSidebarFlag(FeatureFlags.affiliate)
const flagRiskControl = makeSidebarFlag(FeatureFlags.riskControl)
const flagPluginManagement = makeSidebarFlag(FeatureFlags.pluginManagement)
const flagMCP = makeSidebarFlag(FeatureFlags.mcp)
const flagOpsMonitoring = () => adminSettingsStore.opsMonitoringEnabled
const flagAdminPayment = () => adminSettingsStore.paymentEnabled

// Available Channels redirects to our embedded model plaza. Keep one link,
// gated by the same settings as the target, in both sidebar modes.
function channelNavItems(): NavItem[] {
  return [
    { path: '/model-plaza?embedded=1', label: t('nav.modelPlaza'), icon: PlazaTagIcon, featureFlag: flagModelPlaza },
    { path: '/monitor', label: t('nav.channelStatus'), icon: SignalIcon, featureFlag: flagChannelMonitor },
  ]
}

// Administrators already have a dashboard in the management section.
function buildSelfNavItems(withDashboard: boolean): NavItem[] {
  const items: NavItem[] = []
  if (withDashboard) {
    items.push({ path: '/dashboard', label: t('nav.dashboard'), icon: DashboardIcon })
  }
  items.push(
    { path: '/teams', label: t('nav.teams'), icon: TeamIcon, hideInSimpleMode: true, featureFlag: () => teamDirectory.enabled },
    { path: '/keys', label: t('nav.apiKeys'), icon: KeyIcon },
    { path: '/usage', label: t('nav.usage'), icon: ChartIcon, hideInSimpleMode: true },
    ...channelNavItems(),
    { path: '/subscriptions', label: t('nav.mySubscriptions'), icon: CreditCardIcon, hideInSimpleMode: true, featureFlag: flagSubscription },
    { path: '/purchase', label: purchaseNavLabel.value, icon: RechargeSubscriptionIcon, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/orders', label: t('nav.myOrders'), icon: OrderListIcon, hideInSimpleMode: true, featureFlag: flagPayment },
    { path: '/invoices', label: t('nav.myInvoices'), icon: InvoiceIcon, hideInSimpleMode: true, featureFlag: () => flagPayment() && invoiceMode.value !== 'disabled' },
    { path: '/redeem', label: t('nav.redeem'), icon: GiftIcon, hideInSimpleMode: true },
    { path: '/affiliate', label: t('nav.affiliate'), icon: UsersIcon, hideInSimpleMode: true, featureFlag: flagAffiliate },
    { path: '/profile', label: t('nav.profile'), icon: UserIcon },
    { path: '/tickets', label: t('nav.myTickets'), icon: SupportIcon, featureFlag: () => ticketMode.value !== 'disabled' },
    { path: '/settings/mcp', label: t('mcp.title'), icon: MCPIcon, featureFlag: flagMCP },
    ...customMenuItemsForUser.value.map(customLink),
  )
  return items
}

// finalizeNav 合并三重过滤：featureFlag 过滤 + simple 模式过滤。
function finalizeNav(items: NavItem[]): NavItem[] {
  const visible = applyFeatureFlags(items)
  return authStore.isSimpleMode ? visible.filter(item => !item.hideInSimpleMode) : visible
}

const userNavItems = computed(() => finalizeNav(buildSelfNavItems(!isAdmin.value)))

function navigateFromSearch(path: string) {
  handleMenuItemClick(path)
  void router.push(path)
}

// Custom menu items filtered by visibility
const customMenuItemsForUser = computed(() => sidebarCustomItems(appStore.cachedPublicSettings?.custom_menu_items, 'user'))
const customMenuItemsForAdmin = computed(() => sidebarCustomItems(adminSettingsStore.customMenuItems, 'admin'))

// Admin navigation items
const adminNavItems = computed((): NavItem[] => {
  const monitor: NavItem = {
    path: '/admin/channels/monitor', label: t('nav.channelMonitor'), icon: SignalIcon, featureFlag: flagChannelMonitor
  }
  const baseItems: NavItem[] = [
    { path: '/admin/dashboard', label: t('nav.dashboard'), icon: DashboardIcon },
    { path: '/admin/ops', label: t('nav.ops'), icon: { render: () => h(Icon, { name: 'bolt' }) }, featureFlag: flagOpsMonitoring },
    { path: '/admin/image-tasks', label: t('nav.imageTaskReview'), icon: BatchImageIcon },
    { path: '/admin/users', label: t('nav.users'), icon: UsersIcon, hideInSimpleMode: true },
    { path: '/admin/teams', label: t('nav.adminTeams'), icon: TeamIcon },
    { path: '/admin/groups', label: t('nav.groups'), icon: FolderIcon },
    {
      path: '/admin/channels',
      label: t('nav.channelManagement'),
      icon: ChannelIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      children: [
        { path: '/admin/channels/pricing', label: t('nav.channelPricing'), icon: PlazaTagIcon },
        monitor,
      ],
    },
    // 「仅充值」站点连管理端的「订阅管理」入口也一并收起（路由本身不拦截）。
    { path: '/admin/subscriptions', label: t('nav.subscriptions'), icon: CreditCardIcon, hideInSimpleMode: true, featureFlag: flagSubscription },
    { path: '/admin/accounts', label: t('nav.accounts'), icon: GlobeIcon },
    { path: '/admin/upstream-balances', label: t('nav.upstreamBalances'), icon: { render: () => h(Icon, { name: 'dollar' }) } },
    { path: '/admin/upstream-monitor', label: t('nav.accountOperations'), icon: { render: () => h(Icon, { name: 'monitor' }) } },
    { path: '/admin/plugins', label: t('nav.plugins'), icon: PluginIcon, featureFlag: flagPluginManagement },
    { path: '/admin/announcements', label: t('nav.announcements'), icon: BellIcon },
    { path: '/admin/proxies', label: t('nav.proxies'), icon: ServerIcon },
    {
      path: '/admin/security-audit',
      label: t('nav.securityAudit'),
      icon: ShieldIcon,
      expandOnly: true,
      featureFlag: flagRiskControl,
      children: [
        { path: '/admin/risk-control', label: t('nav.contentModeration'), icon: { render: () => h(Icon, { name: 'eye' }) } },
        { path: '/admin/prompt-audit', label: t('nav.promptAudit'), icon: { render: () => h(Icon, { name: 'terminal' }) } },
      ],
    },
    { path: '/admin/redeem', label: t('nav.redeemCodes'), icon: TicketIcon, hideInSimpleMode: true },
    { path: '/admin/promo-codes', label: t('nav.promoCodes'), icon: GiftIcon, hideInSimpleMode: true },
    {
      path: '/admin/affiliates',
      label: t('nav.affiliateManagement'),
      icon: { render: () => h(Icon, { name: 'userPlus' }) },
      hideInSimpleMode: true,
      expandOnly: true,
      featureFlag: flagAffiliate,
      children: [
        { path: '/admin/affiliates/invites', label: t('nav.affiliateInviteRecords'), icon: UsersIcon },
        { path: '/admin/affiliates/rebates', label: t('nav.affiliateRebateRecords'), icon: OrderIcon },
        { path: '/admin/affiliates/transfers', label: t('nav.affiliateTransferRecords'), icon: CreditCardIcon },
      ],
    },
    {
      path: '/admin/orders',
      label: t('nav.orderManagement'),
      icon: OrderIcon,
      hideInSimpleMode: true,
      expandOnly: true,
      featureFlag: flagAdminPayment,
      children: [
        { path: '/admin/orders/dashboard', label: t('nav.paymentDashboard'), icon: ChartIcon },
        { path: '/admin/orders', label: t('nav.orderManagement'), icon: OrderIcon },
        { path: '/admin/orders/invoices', label: t('nav.invoiceManagement'), icon: InvoiceManagementIcon },
        { path: '/admin/orders/plans', label: t('nav.paymentPlans'), icon: CreditCardIcon },
      ],
    },
    { path: '/admin/tickets', label: t('nav.ticketInbox'), icon: TicketInboxIcon },
    { path: '/admin/usage', label: t('nav.usage'), icon: ChartIcon },
    { path: '/admin/connections', label: t('nav.requestDiagnostics'), icon: navIcon('i-lucide-activity') },
    { path: '/admin/audit-logs', label: t('nav.auditLogs'), icon: { render: () => h(Icon, { name: 'document' }) }, hideInSimpleMode: true }
  ]

  const visible = applyFeatureFlags(baseItems)

  // 简易模式保留监控配置，不展开渠道定价、订阅等完整管理菜单。
  if (authStore.isSimpleMode) {
    const filtered = visible.filter(item => !item.hideInSimpleMode)
    if (flagChannelMonitor()) filtered.push(monitor)
    filtered.push({ path: '/keys', label: t('nav.apiKeys'), icon: KeyIcon })
    filtered.push(...applyFeatureFlags(channelNavItems()))
    if (flagMCP()) filtered.push({ path: '/settings/mcp', label: t('mcp.title'), icon: MCPIcon })
    filtered.push({ path: '/admin/settings', label: t('nav.settings'), icon: CogIcon })
    for (const cm of customMenuItemsForAdmin.value) {
      filtered.push(customLink(cm))
    }
    return filtered
  }

  visible.push({ path: '/admin/settings', label: t('nav.settings'), icon: CogIcon })
  for (const cm of customMenuItemsForAdmin.value) {
    visible.push(customLink(cm))
  }
  return visible
})

const tourIds: Record<string, string> = {
  '/admin/accounts': 'sidebar-channel-manage',
  '/admin/groups': 'sidebar-group-manage',
  '/admin/redeem': 'sidebar-wallet',
}
const tourId = (path: string) => tourIds[path]

type Section = { name: string; items: NavItem[] }
function moduleItem(name: string, groups: Section[]): NavItem {
  return {
    path: '#' + name, section: name, expandOnly: true,
    icon: moduleIcons[name], label: t(`nav.sections.${name}`),
    children: moduleLinks(groups, name === 'adminPersonal'),
  }
}

const sections = computed<Section[]>(() => {
  if (!isAdmin.value && appStore.backendModeEnabled) return []
  const personal = userSections(
    userNavItems.value, customMenuItemsForUser.value, window.location.origin,
    appStore.cachedPublicSettings?.billing_menu_order, appStore.cachedPublicSettings?.user_sidebar_order,
  )
  if (!isAdmin.value) return personal
  const management = adminSections(adminNavItems.value, adminSettingsStore.adminSidebarOrder)
  const core = management.find(group => group.name === 'adminCore')
  const buckets = new Map<string, Section[]>()
  for (const group of management) {
    if (group === core) continue
    const name = group.name === 'adminMore' ? 'adminSystem' : group.name
    if (!buckets.has(name)) buckets.set(name, [])
    buckets.get(name)!.push(group)
  }
  if (!authStore.isSimpleMode && personal.length) buckets.set('adminPersonal', personal)
  const modules = Array.from(buckets, ([name, groups]) => moduleItem(name, groups))
    .filter(item => item.children?.length)
  const output: Section[] = core ? [core] : []
  if (modules.length) output.push({ name: 'adminModules', items: modules })
  return output
})

// Search includes collapsed entries without granting access to hidden routes.
const searchSections = computed(() => sections.value.map(section => ({
  name: section.name,
  items: section.items.flatMap(item => item.children?.map(child => ({
    ...child,
    parentLabel: [item.label, child.titleKey && t(child.titleKey), child.parentLabel].filter(Boolean).join(' '),
  })) ?? [item]),
})))

function toggleSidebar() {
  if (desktop.value) appStore.toggleSidebar()
  else closeMobile()
}

function onSidebarEscape(event: KeyboardEvent) {
  // Let the native search dialog handle its own Escape first.
  if (!mobileOpen.value || event.defaultPrevented || (event.target as Element).closest('dialog[open]')) return
  closeMobile()
}

function closeMobile() {
  appStore.setMobileOpen(false)
}

function handleMenuItemClick(itemPath: string) {
  if (mobileOpen.value) closeMobile()

  // Map paths to tour selectors
  const pathToSelector: Record<string, string> = {
    '/admin/groups': '#sidebar-group-manage',
    '/admin/accounts': '#sidebar-channel-manage',
    '/keys': '[data-tour="sidebar-my-keys"]'
  }

  const selector = pathToSelector[itemPath]
  if (selector && onboardingStore.isCurrentStep(selector)) {
    onboardingStore.nextStep(500)
  }
}

function isGroupActive(item: NavItem): boolean {
  if (!item.children) return false
  return item.children.some(child => isNavigationActive(route.path, child.path))
}

function isGroupExpanded(item: NavItem): boolean {
  const override = groupExpandOverrides.value.get(item.path)
  if (override !== undefined) return override
  return isGroupActive(item)
}

// Keep the opened group in the scrollable rail, including when expanding from icon mode.
async function handleGroupClick(item: NavItem, event: MouseEvent) {
  const trigger = event.currentTarget as HTMLElement
  const compact = sidebarCollapsed.value
  if (compact) toggleSidebar()
  const expand = compact || !item.expandOnly || !isGroupExpanded(item)
  groupExpandOverrides.value.set(item.path, expand)
  if (!expand) return
  if (!compact && !item.expandOnly && route.path !== item.path) void router.push(item.path)

  await nextTick()
  const nav = sidebarNavRef.value
  const children = trigger.nextElementSibling
  if (!nav || !children?.classList.contains('admin-children')) return
  const bounds = nav.getBoundingClientRect()
  const top = trigger.getBoundingClientRect().top
  // A long group needs only its first few rows revealed. Keeping the header near
  // the middle also allows for the height change when the compact search expands.
  const first = children.querySelector('.sidebar-link')
  if (!first) return
  const bottom = Math.min(children.getBoundingClientRect().top + children.scrollHeight,
    first.getBoundingClientRect().bottom + nav.clientHeight / 3)
  const offset = Math.min(top - bounds.top - 8, bottom - bounds.bottom + 8)
  if (offset > 0) nav.scrollTop += offset
  else if (top < bounds.top) nav.scrollTop -= bounds.top - top + 8
}

// Retry a failed cold read on the next page, even though the sidebar stays mounted.
const readSettings = inject(settingsReaderKey, undefined)
watch(
  [isAdmin, () => route.path],
  ([admin]) => {
    if (admin && !adminSettingsStore.loaded && !adminSettingsStore.loading) {
      void adminSettingsStore.fetch(false, readSettings)
    }
  },
  { immediate: true, flush: 'post' }
)

function revealActiveLink() {
  const nav = sidebarNavRef.value
  if (!nav || nav.scrollHeight <= nav.clientHeight) return
  const item = nav.querySelector('.sidebar-link-active')?.getBoundingClientRect()
  if (!item) return
  const bounds = nav.getBoundingClientRect()
  if (item.bottom > bounds.bottom) {
    nav.scrollTop += Math.max(item.height, item.bottom - bounds.bottom + 12)
  } else if (item.top < bounds.top) {
    nav.scrollTop -= bounds.top - item.top + 12
  }
}

// A search, history step or redirect may enter a previously collapsed group.
watch(() => route.path, () => groupExpandOverrides.value.clear())
watch(() => route.fullPath, () => {
  const search = sidebarRef.value?.querySelector<HTMLDialogElement>('dialog.nav-search[open]')
  if (search) {
    search.close()
    // Native close is queued. Release the search scroll lock before the
    // router restores this history entry, even if an exit fade was pending.
    search.dispatchEvent(new Event('close'))
  }
  if (mobileOpen.value) closeMobile()
})
watch([() => route.path, sections, sidebarCollapsed, mobileOpen], revealActiveLink, { flush: 'post' })

const owner = authStore.user?.id
const adminOwner = isAdmin.value
onMounted(() => {
  const nav = sidebarNavRef.value
  if (nav && appStore.sidebarScrollTop > 0) nav.scrollTop = appStore.sidebarScrollTop
  void nextTick(revealActiveLink)
})

onBeforeUnmount(() => {
  if (mobileOpen.value) closeMobile()
  if (sidebarNavRef.value && owner === authStore.user?.id && adminOwner === isAdmin.value) {
    appStore.sidebarScrollTop = sidebarNavRef.value.scrollTop
  }
})
</script>

<style scoped>
.admin-children { display: grid; grid-template-rows: 1fr; }
.module-links { min-height: 0; overflow: hidden; }
.module-title {
  margin: 12px 12px 5px;
  font-size: 12px;
  line-height: 18px;
  color: var(--console-muted);
  font-weight: 500;
}
.module-title:first-child { margin-top: 6px; }
.module-links .sidebar-svg-icon :deep(svg) { width: 1rem; height: 1rem; }
@media (prefers-reduced-motion: no-preference) {
  .module-enter-active, .module-leave-active {
    transition: grid-template-rows 190ms ease, opacity 150ms ease;
  }
  .module-enter-from, .module-leave-to { grid-template-rows: 0fr; opacity: 0; }
}

.sidebar-logo {
  flex: 0 0 2.25rem;
  min-width: 2.25rem;
}

.sidebar-header-collapsed {
  gap: 0;
  padding-left: 1.125rem;
  padding-right: 1.125rem;
}

.sidebar-brand {
  min-width: 0;
  flex: 1 1 auto;
  white-space: nowrap;
  transition:
    max-width 0.22s ease,
    opacity 0.14s ease,
    transform 0.14s ease;
  max-width: 12rem;
}

.sidebar-brand-collapsed {
  max-width: 0;
  overflow: hidden;
  opacity: 0;
  transform: translateX(-4px);
  pointer-events: none;
}

.sidebar-brand-title {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.sidebar-tools :deep(.sidebar-link) {
  width: 44px;
  height: 44px;
  padding: 0;
  justify-content: center;
}

.sidebar-link-collapsed {
  gap: 0;
  padding-left: 0.875rem;
  padding-right: 0.875rem;
}

.sidebar-label {
  display: block;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  transition:
    max-width 0.2s ease,
    opacity 0.12s ease,
    transform 0.12s ease;
  max-width: 12rem;
}

.sidebar-label-flex {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
}

.sidebar-label-collapsed {
  max-width: 0;
  opacity: 0;
  transform: translateX(-4px);
  pointer-events: none;
}

/* Custom SVG icon in sidebar: constrain size without overriding uploaded SVG colors */
.sidebar-svg-icon {
  color: currentColor;
}

.sidebar-svg-icon :deep(svg) {
  display: block;
  width: 1.25rem;
  height: 1.25rem;
}
</style>
