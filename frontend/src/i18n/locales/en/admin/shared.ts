export default {
  // Dashboard
  dashboard: {
    title: 'Admin Dashboard',
    description: 'System overview and real-time statistics',
    apiKeys: 'API Keys',
    totalApiKeys: 'Total API Keys',
    activeApiKeys: 'Active Keys',
    accounts: 'Accounts',
    totalAccounts: 'Total Accounts',
    activeAccounts: 'Active Accounts',
    users: 'Users',
    totalUsers: 'Total Users',
    todayRequests: 'Today Requests',
    totalRequests: 'Total Requests',
    todayCost: 'Today Cost',
    totalCost: 'Total Cost',
    newUsersToday: 'New Users Today',
    totalTokens: 'Total Tokens',
    input: 'Input',
    output: 'Output',
    cacheToday: 'Cache (Today)',
    performance: 'Performance',
    avgResponse: 'Avg Response',
    averageTime: 'Average Time',
    active: 'active',
    ok: 'ok',
    err: 'err',
    activeUsers: 'active users',
    create: 'Create',
    userUsageTrend: 'User Usage Trend (Top 12)',
    cache: 'Cache',
    recentUsage: 'Recent Usage',
    actualSpending: 'Actual spending ($)',
    spendingRankingUsage: 'Usage',
    spendShort: 'Spend',
    requestsShort: 'Req',
    tokensShort: 'Tok',
    last7Days: 'Last 7 days',
    noUsageRecords: 'No usage records',
    startUsingApi: 'Once you start using the API, your usage history will appear here.',
    viewAllUsage: 'View all',
    quickActions: 'Quick Actions',
    manageUsers: 'Manage Users',
    viewUserAccounts: 'View and manage user accounts',
    manageAccounts: 'Manage Accounts',
    configureAiAccounts: 'Configure AI platform accounts',
    batchImage: 'Batch Image',
    batchImageDesc: 'Submit jobs and copy agent instructions',
    groupPricing: 'Group Pricing',
    groupPricingDesc: 'Configure batch discount and hold ratio',
    systemSettings: 'System Settings',
    configureSystem: 'Configure system settings',
    refreshFailed: 'Could not refresh the dashboard overview. Showing the previous results.',
    sectionLoadFailed: 'Could not load {section}.',
    sectionRefreshFailed: 'Could not refresh {section}. Showing the previous results.',
    statisticsCalculatedAt: 'Calculated at {time}',
    retry: 'Retry'
  },

  // Users
  users: {
    searchUsers: 'Search by email, username, notes, or API key',
    notes: 'Notes',
    columns: {
      email: 'Email',
      username: 'Username'
    },
    groups: 'Groups',
    deposit: 'Deposit',
    withdraw: 'Withdraw',
    currentBalance: 'Current Balance',
    balanceHistoryTitle: 'User Balance & Concurrency History',
    noBalanceHistory: 'No records found for this user',
    allTypes: 'All Types',
    typeBalance: 'Balance (Redeem)',
    typeAffiliateBalance: 'Balance (Affiliate Transfer)',
    typeAdminBalance: 'Balance (Admin)',
    typeConcurrency: 'Concurrency (Redeem)',
    typeAdminConcurrency: 'Concurrency (Admin)',
    typeSubscription: 'Subscription',
    createdAt: 'Created',
    totalRecharged: 'Total Recharged'
  },

  // Groups
  groups: {
    exclusive: 'Exclusive',
    usageToday: 'Today',
    usageYesterday: 'Yesterday',
    usageTotal: 'Total',
    ratePrecision: 'Use a rate from 0.0001 to 999999.9999 with up to four decimal places. Each batch result must also meet these limits.',
    rateAndAccounts: '{rate}x rate · {count} accounts',
    accountsCount: '{count} accounts',
    platforms: {
      all: 'All Platforms',
      anthropic: 'Anthropic',
      openai: 'OpenAI',
      gemini: 'Gemini',
      antigravity: 'Antigravity',
      grok: 'Grok',
      kimi: 'Kimi',
      zhipu: 'Zhipu GLM',
      deepseek: 'DeepSeek',
      minimax: 'MiniMax',
      opencode_go: 'OpenCode',
      typesafe: 'TypeSafe / Jev',
      ollama_cloud: 'Ollama Cloud',
      composite: 'Composite',
    }
  },

  // Proxies
  proxies: {
    searchProxies: 'Search proxy name or IP...',
    selectorAccountCount: '{count} account | {count} accounts',
    selectorAccountCountTitle: 'Accounts currently using this proxy',
    testConnection: 'Test Connection',
    batchTest: 'Test All Proxies',
    testFailed: 'Failed'
  },

  // Usage Records
  usage: {
    title: 'Usage Records',
    description: 'View and manage all user usage records',
    userFilter: 'User',
    searchUserPlaceholder: 'Search user by email...',
    searchApiKeyPlaceholder: 'Search API key by name...',
    searchAccountPlaceholder: 'Search account by name...',
    selectedUser: 'Selected',
    user: 'User',
    username: 'Username',
    account: 'Account',
    requestId: 'Request ID',
    upstreamRequestId: 'Upstream ID',
    allAccounts: 'All Accounts',
    failedToLoad: 'Failed to load usage records',
    upstreamModelAudit: 'Upstream model audit',
    allUpstreamModelAudit: 'All response model states',
    upstreamModelMismatchOnly: 'Mismatched only',
    upstreamModelMatchedOnly: 'Matched only',
    ipAddress: 'IP',
    failedToLoadUser: 'Failed to load user info',
    tokenRanking: {
      subtitle: 'Per-user token usage for the current filters and time range',
      rowHint: "Click to view this user's usage details",
      userCount: '{count} users',
      columns: {
        user: 'User',
        requests: 'Requests',
        inputTokens: 'Input Tokens',
        outputTokens: 'Output Tokens',
        cacheTokens: 'Cache Tokens',
        totalTokens: 'Total Tokens',
        cost: 'Cost'
      }
    },
    cleanup: {
      button: 'Cleanup',
      title: 'Cleanup Usage Records',
      warning: 'Cleanup is irreversible and will affect historical stats.',
      submit: 'Submit Cleanup',
      submitting: 'Submitting...',
      confirmTitle: 'Confirm Cleanup',
      confirmMessage: 'Are you sure you want to submit this cleanup task? This action cannot be undone.',
      confirmSubmit: 'Confirm Cleanup',
      cancel: 'Cancel',
      cancelConfirmTitle: 'Confirm Cancel',
      cancelConfirmMessage: 'Are you sure you want to cancel this cleanup task?',
      cancelConfirm: 'Confirm Cancel',
      cancelSuccess: 'Cleanup task canceled',
      cancelFailed: 'Failed to cancel cleanup task',
      recentTasks: 'Recent Cleanup Tasks',
      loadingTasks: 'Loading tasks...',
      noTasks: 'No cleanup tasks yet',
      range: 'Range',
      deletedRows: 'Deleted',
      missingRange: 'Please select a date range',
      submitSuccess: 'Cleanup task created',
      submitFailed: 'Failed to create cleanup task',
      loadFailed: 'Failed to load cleanup tasks',
      status: {
        pending: 'Pending',
        running: 'Running',
        succeeded: 'Succeeded',
        failed: 'Failed',
        canceled: 'Canceled'
      }
    }
  },
  accounts: {
    allPlatforms: 'All Platforms',
    allGroups: 'All Groups',
    status: {
      active: 'Active',
      inactive: 'Inactive',
      expired: 'Expired',
      error: 'Error',
      cooldown: 'Cooldown',
      paused: 'Paused',
      limited: 'Limited',
      rateLimited: 'Rate Limited',
      overloaded: 'Overloaded',
      tempUnschedulable: 'Temp Unschedulable',
      quotaExceeded: 'Quota Exceeded',
      unschedulable: 'Unschedulable',
      rateLimitedUntil: 'Rate limited and removed from scheduling. Auto resumes at {time}',
      rateLimitedAutoResume: 'Auto resumes in {time}',
      modelRateLimitedUntil: '{model} rate limited until {time}',
      modelCreditOveragesUntil: '{model} using AI Credits until {time}',
      creditsExhausted: 'Credits Exhausted',
      creditsExhaustedUntil: 'AI Credits exhausted, expected recovery at {time}',
      overloadedUntil: 'Overloaded until {time}',
      viewTempUnschedDetails: 'View temp unschedulable details',
      tempUnschedulableUntil: 'Resumes {time}'
    },
    columns: {
      platformType: 'Platform/Type'
    },
    privacyTrainingOff: 'Training data sharing disabled',
    privacyCfBlocked: 'Blocked by Cloudflare, training may still be on',
    privacyFailed: 'Failed to disable training',
    privacyAntigravitySet: 'Telemetry and marketing emails disabled',
    privacyAntigravityFailed: 'Privacy setting failed',
    subscriptionAbnormal: 'Abnormal',
    subscriptionExpires: 'Expires',
    bulkActions: {
      clear: 'Clear selection'
    },
    searchModels: 'Search models...',
    noMatchingModels: 'No matching models',
    fillRelatedModels: 'Sync latest supported models',
    syncUpstreamModels: 'Sync upstream supported models',
    syncUpstreamModelsLoading: 'Syncing upstream...',
    syncUpstreamModelsSuccess: 'Synced {count} new model(s) from upstream ({total} upstream total)',
    syncUpstreamModelsNoChanges: 'All {count} upstream model(s) are already in the whitelist',
    syncUpstreamModelsEmpty: 'Upstream returned no models to sync',
    syncUpstreamModelsFailed: 'Failed to sync upstream models',
    syncUpstreamModelsError: 'Failed to sync upstream models: {message}',
    syncUpstreamModelsMetadataIncomplete:
      'Model IDs were synced, but no capability metadata could be updated.',
    syncUpstreamModelsMetadataPartial:
      'Some model capabilities were updated; remaining models are still incomplete.',
    clearAllModels: 'Clear all models',
    customModelName: 'Custom model name',
    enterCustomModelName: 'Enter custom model name',
    addModel: 'Add',
    modelExists: 'Model already exists',
    modelWildcardNotSupported: 'Wildcards are not supported in the model whitelist. Enter an exact model name.',
    modelMappingConflict: 'A mapping already exists for {from} → {to}. Modify or remove it under Model Mapping before adding this whitelist model',
    modelCount: '{count} models',
    grokModelDiagnostics: {
      configuredFallback: 'No live upstream catalog was returned. The saved configuration was kept and fallback model IDs were not added.'
    },
    noProxy: 'No Proxy',
    leaveEmptyToKeep: 'Leave empty to keep current key'
  },
  ops: {
    timeRange: {
      '5m': 'Last 5 minutes',
      '30m': 'Last 30 minutes',
      '1h': 'Last 1 hour',
      '1d': 'Last 1 day',
      '15d': 'Last 15 days',
      '6h': 'Last 6 hours',
      '24h': 'Last 24 hours',
      '7d': 'Last 7 days',
      '30d': 'Last 30 days',
      custom: 'Custom Range'
    },
    customTimeRange: {
      startTime: 'Start Time',
      endTime: 'End Time'
    }
  },
  settings: {
    customMenu: {
      moveUp: 'Move Up',
      moveDown: 'Move Down'
    },
    tabs: {
      features: 'Feature Switches'
    }
  }
}
