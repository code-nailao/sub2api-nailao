import type { RouteRecordRaw } from 'vue-router'

const teamsView = () => import('@/features/sources/teams/TeamsView.vue')
const ticketsView = () => import('@/features/sources/tickets/TicketsView.vue')
const invoicesView = () => import('@/features/sources/invoices/InvoicesView.vue')
const invoiceAccess = { requiresAuth: true, requiresAdmin: false, requiresPayment: true }
const adminInvoiceAccess = { ...invoiceAccess, requiresAdmin: true }
const userInvoiceAccess = { ...invoiceAccess, supportMode: 'invoice_mode' } as const
const invoiceIntake = { ...userInvoiceAccess, pausedDestination: '/invoices/records' } as const
const ticketAccess = { requiresAuth: true, requiresAdmin: false, supportMode: 'ticket_mode' } as const

export const routes: RouteRecordRaw[] = [
  // ==================== Setup Routes ====================
  {
    path: '/setup',
    name: 'Setup',
    component: () => import('@/views/setup/SetupWizardView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Setup'
    }
  },

  // ==================== Public Routes ====================
  {
    path: '/home',
    name: 'Home',
    component: () => import('@/views/HomeView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Home'
    }
  },
  {
    path: '/login',
    name: 'Login',
    component: () => import('@/views/auth/LoginView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Login',
      titleKey: 'home.login'
    }
  },
  {
    path: '/register',
    name: 'Register',
    component: () => import('@/views/auth/RegisterView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Register',
      titleKey: 'auth.createAccount'
    }
  },
  {
    path: '/email-verify',
    name: 'EmailVerify',
    component: () => import('@/views/auth/EmailVerifyView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Verify Email'
    }
  },
  {
    path: '/auth/callback',
    name: 'OAuthCallback',
    alias: '/auth/oauth/callback',
    component: () => import('@/views/auth/OAuthCallbackView.vue'),
    meta: {
      requiresAuth: false,
      title: 'OAuth Callback',
      titleKey: 'auth.oauthCallbackPageTitle'
    }
  },
  {
    path: '/auth/linuxdo/callback',
    name: 'LinuxDoOAuthCallback',
    component: () => import('@/views/auth/LinuxDoCallbackView.vue'),
    meta: {
      requiresAuth: false,
      title: 'LinuxDo OAuth Callback',
      titleKey: 'auth.linuxdoCallbackPageTitle'
    }
  },
  {
    path: '/auth/wechat/callback',
    name: 'WeChatOAuthCallback',
    component: () => import('@/views/auth/WechatCallbackView.vue'),
    meta: {
      requiresAuth: false,
      title: 'WeChat OAuth Callback',
      titleKey: 'auth.wechatCallbackPageTitle'
    }
  },
  {
    path: '/auth/wechat/payment/callback',
    name: 'WeChatPaymentOAuthCallback',
    component: () => import('@/views/auth/WechatPaymentCallbackView.vue'),
    meta: {
      requiresAuth: false,
      title: 'WeChat Payment Callback',
      titleKey: 'auth.wechatPaymentCallbackPageTitle'
    }
  },
  {
    path: '/auth/dingtalk/callback',
    name: 'DingTalkOAuthCallback',
    component: () => import('@/views/auth/DingTalkCallbackView.vue'),
    meta: {
      requiresAuth: false,
      title: 'DingTalk OAuth Callback',
      titleKey: 'auth.dingtalkCallbackPageTitle'
    }
  },
  {
    path: '/auth/dingtalk/email-completion',
    name: 'dingtalk-email-completion',
    component: () => import('@/views/auth/DingTalkEmailCompletionView.vue'),
    meta: {
      requiresAuth: false,
      title: 'DingTalk Email Completion'
    }
  },
  {
    path: '/auth/oidc/callback',
    name: 'OIDCOAuthCallback',
    component: () => import('@/views/auth/OidcCallbackView.vue'),
    meta: {
      requiresAuth: false,
      title: 'OIDC OAuth Callback',
      titleKey: 'auth.oidcCallbackPageTitle'
    }
  },
  {
    path: '/forgot-password',
    name: 'ForgotPassword',
    component: () => import('@/views/auth/ForgotPasswordView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Forgot Password',
      titleKey: 'auth.forgotPasswordTitle'
    }
  },
  {
    path: '/reset-password',
    name: 'ResetPassword',
    component: () => import('@/views/auth/ResetPasswordView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Reset Password'
    }
  },
  {
    path: '/key-usage',
    name: 'KeyUsage',
    component: () => import('@/views/KeyUsageView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Key Usage',
    }
  },
  {
    path: '/legal/:documentId',
    name: 'LegalDocument',
    component: () => import('@/views/public/LegalDocumentView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Legal Document'
    }
  },
  {
    path: '/model-plaza',
    name: 'ModelPlaza',
    // Sources 实现：上游 views/ModelPlazaView.vue 保持不动，这里只切换实现入口。
    component: () => import('@/features/sources/model-plaza/SourcesModelPlazaView.vue'),
    meta: {
      requiresAuth: false,
      title: 'Model Plaza',
      titleKey: 'modelPlaza.title'
    }
  },

  // ==================== User Routes ====================
  {
    path: '/',
    redirect: '/home'
  },
  {
    path: '/dashboard',
    name: 'Dashboard',
    component: () => import('@/views/user/DashboardView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Dashboard',
      titleKey: 'dashboard.title',
      descriptionKey: 'dashboard.welcomeMessage'
    }
  },
  {
    path: '/teams/:id(\\d+)?',
    name: 'Teams',
    component: teamsView,
    meta: { requiresAuth: true, requiresAdmin: false, title: 'Teams', titleKey: 'nav.teams' }
  },
  {
    path: '/admin/teams/:id(\\d+)?',
    name: 'AdminTeams',
    component: teamsView,
    meta: { requiresAuth: true, requiresAdmin: true, title: 'Team Management', titleKey: 'nav.adminTeams' }
  },
  {
    path: '/keys',
    name: 'Keys',
    component: () => import('@/views/user/KeysView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'API Keys',
      titleKey: 'keys.title',
      descriptionKey: 'keys.description'
    }
  },
  {
    path: '/batch-image',
    name: 'BatchImageGuide',
    alias: '/docs/batch-image',
    component: () => import('@/views/user/BatchImageGuideView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Batch Image Guide',
      titleKey: 'batchImageGuide.title',
      descriptionKey: 'batchImageGuide.description'
    }
  },
  {
    path: '/usage',
    name: 'Usage',
    component: () => import('@/views/user/UsageView.vue'),
    props: route => ({ billingDate: typeof route.query.date === 'string' ? route.query.date : undefined }),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Usage Records',
      titleKey: 'usage.title',
      descriptionKey: 'usage.description'
    }
  },
  {
    path: '/redeem',
    name: 'Redeem',
    component: () => import('@/views/user/RedeemView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Redeem Code',
      titleKey: 'redeem.title',
      descriptionKey: 'redeem.description'
    }
  },
  {
    path: '/affiliate',
    name: 'Affiliate',
    component: () => import('@/views/user/AffiliateView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Affiliate',
      titleKey: 'affiliate.title',
      descriptionKey: 'affiliate.description'
    }
  },
  {
    // 可用渠道已下线：模型清单统一由模型广场（按模型去重 + 分组倍率）展示，
    // 旧链接仍可打开，直接落到后台内嵌形态的广场。
    path: '/available-channels',
    name: 'UserAvailableChannels',
    redirect: () => ({ path: '/model-plaza', query: { embedded: '1' } })
  },
  {
    path: '/settings/mcp',
    name: 'MCP',
    component: () => import('@/views/user/MCPView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'MCP Connection',
      titleKey: 'mcp.title',
      descriptionKey: 'mcp.description'
    }
  },
  {
    path: '/oauth/mcp/authorize',
    name: 'MCPOAuthAuthorize',
    component: () => import('@/views/auth/MCPOAuthAuthorizeView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Authorize MCP Application',
      titleKey: 'mcp.consentTitle'
    }
  },
  {
    path: '/tickets',
    name: 'Tickets',
    component: ticketsView,
    meta: { ...ticketAccess, title: 'My Tickets', titleKey: 'nav.myTickets' }
  },
  {
    path: '/tickets/new',
    name: 'NewTicket',
    component: ticketsView,
    meta: { ...ticketAccess, pausedDestination: '/tickets', title: 'New Ticket', titleKey: 'nav.newTicket' }
  },
  {
    path: '/tickets/:id',
    name: 'TicketDetail',
    component: ticketsView,
    meta: { ...ticketAccess, title: 'Ticket Details', titleKey: 'nav.ticketDetail' }
  },
  {
    path: '/profile',
    name: 'Profile',
    component: () => import('@/views/user/ProfileView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Profile',
      titleKey: 'profile.title',
      descriptionKey: 'profile.description'
    }
  },
  {
    path: '/subscriptions',
    name: 'Subscriptions',
    component: () => import('@/views/user/SubscriptionsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'My Subscriptions',
      titleKey: 'userSubscriptions.title',
      descriptionKey: 'userSubscriptions.description',
      requiresSubscription: true
    }
  },
  {
    path: '/purchase',
    name: 'PurchaseSubscription',
    component: () => import('@/views/user/PaymentView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Purchase Subscription',
      titleKey: 'nav.buySubscription',
      descriptionKey: 'purchase.description',
      requiresPayment: true
    }
  },
  {
    path: '/billing',
    name: 'BalanceHistory',
    component: () => import('@/views/user/UserOrdersView.vue'),
    meta: { requiresAuth: true, requiresAdmin: false, title: 'Balance history', titleKey: 'nav.balanceHistory' }
  },
  {
    path: '/orders',
    name: 'OrderList',
    component: () => import('@/views/user/UserOrdersView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'My Orders',
      titleKey: 'nav.myOrders',
      requiresPayment: true
    }
  },
  {
    path: '/invoices',
    name: 'Invoices',
    component: invoicesView,
    meta: { ...invoiceIntake, title: 'My Invoices', titleKey: 'nav.myInvoices' }
  },
  {
    path: '/invoices/records',
    name: 'InvoiceRecords',
    component: invoicesView,
    meta: { ...userInvoiceAccess, title: 'Invoice History', titleKey: 'nav.invoiceRecords' }
  },
  {
    path: '/invoices/headers',
    name: 'InvoiceHeaders',
    component: invoicesView,
    meta: { ...invoiceIntake, title: 'Billing Profiles', titleKey: 'nav.invoiceHeaders' }
  },
  {
    path: '/invoices/headers/new',
    name: 'NewInvoiceHeader',
    component: invoicesView,
    meta: { ...invoiceIntake, title: 'New Billing Profile', titleKey: 'nav.newInvoiceHeader' }
  },
  {
    path: '/invoices/headers/:id/edit',
    name: 'EditInvoiceHeader',
    component: invoicesView,
    meta: { ...invoiceIntake, title: 'Edit Billing Profile', titleKey: 'nav.editInvoiceHeader' }
  },
  {
    path: '/payment/qrcode',
    name: 'PaymentQRCode',
    component: () => import('@/views/user/PaymentQRCodeView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Payment',
      titleKey: 'payment.qr.scanToPay',
      requiresPayment: true
    }
  },
  {
    path: '/payment/result',
    name: 'PaymentResult',
    component: () => import('@/views/user/PaymentResultView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Payment Result',
      titleKey: 'payment.result.title',
      requiresPayment: false
    }
  },
  {
    path: '/payment/stripe',
    name: 'StripePayment',
    component: () => import('@/views/user/StripePaymentView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Stripe Payment',
      titleKey: 'payment.stripePay',
      requiresPayment: false
    }
  },
  {
    path: '/payment/airwallex',
    name: 'AirwallexPayment',
    component: () => import('@/views/user/AirwallexPaymentView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Airwallex Payment',
      titleKey: 'payment.airwallexPay',
      requiresPayment: false
    }
  },
  {
    path: '/payment/stripe-popup',
    name: 'StripePopup',
    component: () => import('@/views/user/StripePopupView.vue'),
    meta: {
      requiresAuth: false,
      requiresAdmin: false,
      title: 'Payment',
      requiresPayment: false
    }
  },
  {
    path: '/custom/sources-upstream-balance',
    redirect: '/admin/upstream-balances',
    meta: { requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/custom/:id',
    name: 'CustomPage',
    component: () => import('@/views/user/CustomPageView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Custom Page',
      titleKey: 'customPage.title',
    }
  },

  // ==================== Admin Routes ====================
  {
    path: '/admin',
    redirect: '/admin/dashboard'
  },
  {
    path: '/admin/dashboard',
    name: 'AdminDashboard',
    component: () => import('@/views/admin/DashboardView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Admin Dashboard',
      titleKey: 'admin.dashboard.title',
      descriptionKey: 'admin.dashboard.description'
    }
  },
  {
    path: '/admin/ops',
    name: 'AdminOps',
    component: () => import('@/views/admin/ops/OpsDashboard.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Ops Monitoring',
      titleKey: 'admin.ops.title',
      descriptionKey: 'admin.ops.description'
    }
  },
  {
    path: '/admin/audit-logs',
    name: 'AdminAuditLogs',
    component: () => import('@/views/admin/AuditLogView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Audit Logs',
      titleKey: 'admin.audit.title',
      descriptionKey: 'admin.audit.description'
    }
  },
  {
    path: '/admin/users',
    name: 'AdminUsers',
    component: () => import('@/views/admin/UsersView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'User Management',
      titleKey: 'admin.users.title',
      descriptionKey: 'admin.users.description'
    }
  },
  {
    path: '/admin/groups',
    name: 'AdminGroups',
    component: () => import('@/views/admin/GroupsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Group Management',
      titleKey: 'admin.groups.title',
      descriptionKey: 'admin.groups.description'
    }
  },
  {
    path: '/admin/channels',
    redirect: '/admin/channels/pricing'
  },
  {
    path: '/admin/channels/pricing',
    name: 'AdminChannels',
    component: () => import('@/views/admin/ChannelsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Channel Management',
      titleKey: 'admin.channels.title',
      descriptionKey: 'admin.channels.description'
    }
  },
  {
    path: '/admin/channels/monitor',
    name: 'AdminChannelMonitor',
    component: () => import('@/views/admin/ChannelMonitorView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Channel Monitor',
      titleKey: 'admin.channelMonitor.title',
      descriptionKey: 'admin.channelMonitor.description'
    }
  },
  {
    path: '/monitor',
    name: 'ChannelStatus',
    component: () => import('@/views/user/ChannelStatusView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: false,
      title: 'Channel Status',
      titleKey: 'nav.channelStatus'
    }
  },
  {
    path: '/admin/subscriptions',
    name: 'AdminSubscriptions',
    component: () => import('@/views/admin/SubscriptionsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Subscription Management',
      titleKey: 'admin.subscriptions.title',
      descriptionKey: 'admin.subscriptions.description'
    }
  },
  {
    path: '/admin/accounts',
    name: 'AdminAccounts',
    component: () => import('@/views/admin/AccountsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Account Management',
      titleKey: 'admin.accounts.title',
      descriptionKey: 'admin.accounts.description'
    }
  },
  {
    path: '/admin/upstream-monitor',
    name: 'AdminUpstreamMonitor',
    component: () => import('@/features/sources/operations/sites/UpstreamMonitorView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      accountOperations: true,
      title: 'Assets and sites',
      titleKey: 'nav.sitesOperations'
    }
  },
  {
    path: '/admin/account-ops',
    name: 'AdminAccountOps',
    component: () => import('@/features/sources/operations/notices/AccountOpsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      accountOperations: true,
      title: 'Account notifications',
      titleKey: 'nav.noticesOperations'
    }
  },
  {
    path: '/admin/account-ops/channels',
    name: 'AdminAccountOpsChannels',
    component: () => import('@/features/sources/operations/notices/AccountOpsView.vue'),
    props: { section: 'channels' },
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      accountOperations: true,
      title: 'Account notifications',
      titleKey: 'nav.noticesOperations'
    }
  },
  {
    path: '/admin/account-ops/rules',
    name: 'AdminAccountOpsRules',
    component: () => import('@/features/sources/operations/notices/AccountOpsView.vue'),
    props: { section: 'rules' },
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      accountOperations: true,
      title: 'Account notifications',
      titleKey: 'nav.noticesOperations'
    }
  },
  {
    path: '/admin/account-ops/records',
    name: 'AdminAccountOpsRecords',
    component: () => import('@/features/sources/operations/notices/AccountOpsView.vue'),
    props: { section: 'records' },
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      accountOperations: true,
      title: 'Account notifications',
      titleKey: 'nav.noticesOperations'
    }
  },
  {
    path: '/admin/ops-automation',
    name: 'AdminOpsAutomation',
    component: () => import('@/features/sources/operations/automation/OpsAutomationView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      accountOperations: true,
      title: 'Account automation',
      titleKey: 'nav.automationOperations'
    }
  },
  {
    path: '/admin/credential-guard',
    name: 'AdminCredentialGuard',
    component: () => import('@/features/sources/operations/health/CredentialGuardView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      accountOperations: true,
      title: 'Credential health',
      titleKey: 'nav.healthOperations'
    }
  },
  {
    path: '/admin/upstream-balances',
    name: 'AdminUpstreamBalances',
    component: () => import('@/features/sources/balances/UpstreamBalancesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Upstream balances',
      titleKey: 'upstreamBalances.title',
      descriptionKey: 'upstreamBalances.description'
    }
  },
  {
    path: '/admin/image-tasks',
    name: 'SourcesImageTaskReview',
    component: () => import('@/features/sources/ImageTaskReview.vue'),
    meta: { requiresAuth: true, requiresAdmin: true, title: 'Image exceptions', titleKey: 'nav.imageTaskReview' }
  },
  {
    path: '/admin/plugins',
    name: 'AdminPlugins',
    component: () => import('@/views/admin/PluginsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Plugin Management',
      titleKey: 'admin.plugins.title',
      descriptionKey: 'admin.plugins.description'
    }
  },
  {
    path: '/admin/announcements',
    name: 'AdminAnnouncements',
    component: () => import('@/views/admin/AnnouncementsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Announcements',
      titleKey: 'admin.announcements.title',
      descriptionKey: 'admin.announcements.description'
    }
  },
  {
    path: '/admin/proxies',
    name: 'AdminProxies',
    component: () => import('@/views/admin/ProxiesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Proxy Management',
      titleKey: 'admin.proxies.title',
      descriptionKey: 'admin.proxies.description'
    }
  },
  {
    path: '/admin/tickets',
    name: 'AdminTickets',
    component: ticketsView,
    meta: { requiresAuth: true, requiresAdmin: true, title: 'Ticket management', titleKey: 'nav.ticketInbox' }
  },
  {
    path: '/admin/tickets/:id',
    name: 'AdminTicketDetail',
    component: ticketsView,
    meta: { requiresAuth: true, requiresAdmin: true, title: 'Ticket Details', titleKey: 'nav.ticketDetail' }
  },
  {
    path: '/admin/redeem',
    name: 'AdminRedeem',
    component: () => import('@/views/admin/RedeemView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Redeem Code Management',
      titleKey: 'admin.redeem.title',
      descriptionKey: 'admin.redeem.description'
    }
  },
  {
    path: '/admin/promo-codes',
    name: 'AdminPromoCodes',
    component: () => import('@/views/admin/PromoCodesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Promo Code Management',
      titleKey: 'admin.promo.title',
      descriptionKey: 'admin.promo.description'
    }
  },
  {
    path: '/admin/settings',
    name: 'AdminSettings',
    component: () => import('@/views/admin/SettingsView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'System Settings',
      titleKey: 'admin.settings.title',
      descriptionKey: 'admin.settings.description'
    }
  },
  {
    path: '/admin/risk-control',
    name: 'AdminRiskControl',
    component: () => import('@/views/admin/RiskControlView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Risk Control',
      titleKey: 'admin.riskControl.title',
      descriptionKey: 'admin.riskControl.description',
      requiresRiskControl: true
    }
  },
  {
    path: '/admin/prompt-audit',
    name: 'AdminPromptAudit',
    component: () => import('@/features/prompt-audit/PromptAuditView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Prompt Audit',
      titleKey: 'admin.promptAudit.title',
      descriptionKey: 'admin.promptAudit.description',
      requiresRiskControl: true
    }
  },
  {
    path: '/admin/connections',
    name: 'AdminConnections',
    component: () => import('@/features/sources/diagnostics/ConnectionDiagnosticsView.vue'),
    meta: { requiresAuth: true, requiresAdmin: true, title: 'Connection diagnostics', titleKey: 'nav.requestDiagnostics' }
  },
  {
    path: '/admin/usage',
    name: 'AdminUsage',
    component: () => import('@/views/admin/UsageView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Usage Records',
      titleKey: 'admin.usage.title',
      descriptionKey: 'admin.usage.description'
    }
  },
  {
    path: '/admin/affiliates',
    redirect: '/admin/affiliates/invites'
  },
  {
    path: '/admin/affiliates/invites',
    name: 'AdminAffiliateInvites',
    component: () => import('@/views/admin/affiliates/AdminAffiliateInvitesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Affiliate Invite Records',
      titleKey: 'nav.affiliateInviteRecords',
      descriptionKey: 'admin.affiliates.invitesDescription'
    }
  },
  {
    path: '/admin/affiliates/rebates',
    name: 'AdminAffiliateRebates',
    component: () => import('@/views/admin/affiliates/AdminAffiliateRebatesView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Affiliate Rebate Records',
      titleKey: 'nav.affiliateRebateRecords',
      descriptionKey: 'admin.affiliates.rebatesDescription'
    }
  },
  {
    path: '/admin/affiliates/transfers',
    name: 'AdminAffiliateTransfers',
    component: () => import('@/views/admin/affiliates/AdminAffiliateTransfersView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Affiliate Transfer Records',
      titleKey: 'nav.affiliateTransferRecords',
      descriptionKey: 'admin.affiliates.transfersDescription'
    }
  },


  // ==================== Payment Admin Routes ====================
  {
    path: '/admin/orders/dashboard',
    name: 'AdminPaymentDashboard',
    component: () => import('@/views/admin/orders/AdminPaymentDashboardView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Payment Dashboard',
      titleKey: 'nav.paymentDashboard',
      requiresPayment: true
    }
  },
  {
    path: '/admin/orders',
    name: 'AdminOrders',
    component: () => import('@/views/admin/orders/AdminOrdersView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Order Management',
      titleKey: 'nav.orderManagement',
      requiresPayment: true
    }
  },
  {
    path: '/admin/orders/invoices',
    name: 'AdminInvoices',
    component: invoicesView,
    meta: { ...adminInvoiceAccess, title: 'Invoice Management', titleKey: 'nav.invoiceManagement' }
  },
  {
    path: '/admin/orders/invoices/settings',
    name: 'AdminInvoiceSettings',
    component: () => import('@/features/sources/invoices/InvoiceSettings.vue'),
    meta: { ...adminInvoiceAccess, title: 'Invoice Settings', titleKey: 'nav.invoiceSettings' }
  },
  {
    path: '/admin/orders/invoices/credit',
    name: 'AdminCreditRegistration',
    component: () => import('@/features/sources/credits/CreditRegistrationView.vue'),
    meta: { ...adminInvoiceAccess, title: 'Register Credit', titleKey: 'nav.creditRegistration' }
  },
  {
    path: '/admin/orders/plans',
    name: 'AdminPaymentPlans',
    component: () => import('@/views/admin/orders/AdminPaymentPlansView.vue'),
    meta: {
      requiresAuth: true,
      requiresAdmin: true,
      title: 'Subscription Plans',
      titleKey: 'nav.paymentPlans',
      requiresPayment: true
    }
  },

  // ==================== 404 Not Found ====================
  {
    path: '/:pathMatch(.*)*',
    name: 'NotFound',
    component: () => import('@/views/NotFoundView.vue'),
    meta: {
      title: '404 Not Found'
    }
  }
]
