export default {
  // Dashboard
  dashboard: {
    title: '管理控制台',
    description: '系统概览与统计数据',
    apiKeys: 'API 密钥',
    totalApiKeys: 'API 密钥总数',
    activeApiKeys: '活跃密钥',
    users: '用户',
    totalUsers: '用户总数',
    activeUsers: '活跃用户',
    accounts: '账号',
    totalAccounts: '账号总数',
    activeAccounts: '活跃账号',
    todayRequests: '今日请求',
    totalRequests: '总请求数',
    todayCost: '今日消费',
    totalCost: '总消费',
    newUsersToday: '今日新增用户',
    totalTokens: '总 Token',
    input: '输入',
    output: '输出',
    cacheToday: '今日缓存',
    performance: '性能指标',
    avgResponse: '平均响应',
    averageTime: '平均时间',
    active: '活跃',
    ok: '正常',
    err: '错误',
    create: '创建',
    userUsageTrend: '用户使用趋势（Top 12）',
    cache: '缓存',
    recentUsage: '最近使用',
    actualSpending: '实际消费 ($)',
    spendingRankingUsage: '用量',
    spendShort: '消费',
    requestsShort: '请求',
    tokensShort: 'Token',
    last7Days: '近 7 天',
    noUsageRecords: '暂无使用记录',
    startUsingApi: '开始使用 API 后，使用历史将显示在这里。',
    viewAllUsage: '查看全部',
    quickActions: '快捷操作',
    manageUsers: '管理用户',
    viewUserAccounts: '查看和管理用户账户',
    manageAccounts: '管理账号',
    configureAiAccounts: '配置 AI 平台账号',
    batchImage: '批量生图',
    batchImageDesc: '提交任务、复制 Agent 调用说明',
    groupPricing: '分组定价',
    groupPricingDesc: '设置批量折扣和冻结比例',
    systemSettings: '系统设置',
    configureSystem: '配置系统设置',
    refreshFailed: '仪表盘概览刷新失败，当前显示上次加载的数据',
    sectionLoadFailed: '加载{section}失败',
    sectionRefreshFailed: '{section}刷新失败，当前显示上次加载的数据',
    statisticsCalculatedAt: '统计完成于 {time}',
    retry: '重试'
  },

  // Users Management
  users: {
    searchUsers: '邮箱/用户名/备注/API Key 模糊搜索',
    notes: '备注',
    columns: {
      email: '邮箱',
      username: '用户名'
    },
    groups: '分组',
    currentBalance: '当前余额',
    deposit: '充值',
    withdraw: '退款',
    balanceHistoryTitle: '用户余额和并发变动记录',
    noBalanceHistory: '暂无变动记录',
    allTypes: '全部类型',
    typeBalance: '余额（兑换码）',
    typeAffiliateBalance: '余额（返利转入）',
    typeAdminBalance: '余额（管理员调整）',
    typeConcurrency: '并发（兑换码）',
    typeAdminConcurrency: '并发（管理员调整）',
    typeSubscription: '订阅',
    createdAt: '创建时间',
    totalRecharged: '总充值'
  },

  // Groups Management
  groups: {
    usageToday: '今日',
    usageYesterday: '昨日',
    usageTotal: '累计',
    exclusive: '专属',
    platforms: {
      all: '全部平台',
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
    },
    rateAndAccounts: '{rate}x 费率 · {count} 个账号',
    accountsCount: '{count} 个账号'
  },

  // Proxies Management
  proxies: {
    searchProxies: '搜索代理名称或 IP...',
    selectorAccountCount: '{count} 个账号',
    selectorAccountCountTitle: '当前绑定此代理的账号数',
    testConnection: '测试连接',
    batchTest: '批量测试',
    testFailed: '失败'
  },

  // Usage Records
  usage: {
    title: '使用记录',
    description: '查看和管理所有用户的使用记录',
    userFilter: '用户',
    searchUserPlaceholder: '按邮箱搜索用户...',
    searchApiKeyPlaceholder: '按名称搜索 API 密钥...',
    searchAccountPlaceholder: '按名称搜索账号...',
    selectedUser: '已选择',
    user: '用户',
    username: '用户名',
    account: '账户',
    requestId: '请求ID',
    upstreamRequestId: '上游ID',
    allAccounts: '全部账户',
    failedToLoad: '加载使用记录失败',
    upstreamModelAudit: '上游模型审计',
    allUpstreamModelAudit: '全部响应模型状态',
    upstreamModelMismatchOnly: '仅不一致',
    upstreamModelMatchedOnly: '仅一致',
    ipAddress: 'IP',
    failedToLoadUser: '加载用户信息失败',
    tokenRanking: {
      subtitle: '按当前筛选与时间范围统计每个用户的 Token 用量',
      rowHint: '点击查看该用户的用量明细',
      userCount: '共 {count} 位用户',
      columns: {
        user: '用户',
        requests: '请求数',
        inputTokens: '输入 Token',
        outputTokens: '输出 Token',
        cacheTokens: '缓存 Token',
        totalTokens: '总 Token',
        cost: '费用'
      }
    },
    cleanup: {
      button: '清理',
      title: '清理使用记录',
      warning: '清理不可恢复，且会影响历史统计回看。',
      submit: '提交清理',
      submitting: '提交中...',
      confirmTitle: '确认清理',
      confirmMessage: '确定要提交清理任务吗？清理不可恢复。',
      confirmSubmit: '确认清理',
      cancel: '取消任务',
      cancelConfirmTitle: '确认取消',
      cancelConfirmMessage: '确定要取消该清理任务吗？',
      cancelConfirm: '确认取消',
      cancelSuccess: '清理任务已取消',
      cancelFailed: '取消清理任务失败',
      recentTasks: '最近清理任务',
      loadingTasks: '正在加载任务...',
      noTasks: '暂无清理任务',
      range: '时间范围',
      deletedRows: '删除数量',
      missingRange: '请选择时间范围',
      submitSuccess: '清理任务已创建',
      submitFailed: '创建清理任务失败',
      loadFailed: '加载清理任务失败',
      status: {
        pending: '待执行',
        running: '执行中',
        succeeded: '已完成',
        failed: '失败',
        canceled: '已取消'
      }
    }
  },
  accounts: {
    // Filter options
    allPlatforms: '全部平台',
    allGroups: '全部分组',
    columns: {
      platformType: '平台/类型'
    },
    privacyTrainingOff: '已关闭训练数据共享',
    privacyCfBlocked: '被 Cloudflare 拦截，训练可能仍开启',
    privacyFailed: '关闭训练数据共享失败',
    privacyAntigravitySet: '已关闭遥测和营销邮件',
    privacyAntigravityFailed: '隐私设置失败',
    subscriptionAbnormal: '异常',
    subscriptionExpires: '到期',
    status: {
      active: '正常',
      inactive: '停用',
      expired: '已过期',
      error: '错误',
      cooldown: '冷却中',
      paused: '暂停',
      limited: '限流',
      rateLimited: '限流中',
      overloaded: '过载中',
      tempUnschedulable: '临时不可调度',
      quotaExceeded: '配额超限',
      unschedulable: '不可调度',
      rateLimitedUntil: '限流中，当前不参与调度，预计 {time} 自动恢复',
      rateLimitedAutoResume: '{time} 自动恢复',
      modelRateLimitedUntil: '{model} 限流至 {time}',
      modelCreditOveragesUntil: '{model} 正在使用 AI Credits，至 {time}',
      creditsExhausted: '积分已用尽',
      creditsExhaustedUntil: 'AI Credits 已用尽，预计 {time} 恢复',
      overloadedUntil: '负载过重，重置时间：{time}',
      viewTempUnschedDetails: '查看临时不可调度详情',
      tempUnschedulableUntil: '预计 {time} 恢复'
    },
    bulkActions: {
      clear: '清除选择'
    },
    searchModels: '搜索模型...',
    noMatchingModels: '没有匹配的模型',
    fillRelatedModels: '同步最新支持模型',
    syncUpstreamModels: '同步上游支持的模型',
    syncUpstreamModelsLoading: '同步上游中...',
    syncUpstreamModelsSuccess: '已从上游同步 {count} 个新模型（上游共 {total} 个）',
    syncUpstreamModelsNoChanges: '上游 {count} 个模型均已在白名单中',
    syncUpstreamModelsEmpty: '上游没有返回可同步的模型',
    syncUpstreamModelsFailed: '同步上游模型失败',
    syncUpstreamModelsError: '同步上游模型失败：{message}',
    syncUpstreamModelsMetadataIncomplete: '模型 ID 已同步，但未能更新任何能力元数据。',
    syncUpstreamModelsMetadataPartial: '已更新部分模型的能力元数据；其余模型能力仍不完整。',
    clearAllModels: '清除所有模型',
    customModelName: '自定义模型名称',
    enterCustomModelName: '输入自定义模型名称',
    addModel: '填入',
    modelExists: '该模型已存在',
    modelWildcardNotSupported: '模型白名单不支持通配符，请输入完整的模型名称。',
    modelMappingConflict: '该模型已配置映射 {from} → {to}，请在模型映射中修改或删除后再添加白名单模型',
    modelCount: '{count} 个模型',
    grokModelDiagnostics: {
      configuredFallback: '未获得实时上游目录，已保留现有配置，不会把回退模型追加到表单。'
    },
    noProxy: '无代理',
    leaveEmptyToKeep: '留空以保持当前密钥'
  },
  ops: {
    timeRange: {
      '5m': '近5分钟',
      '30m': '近30分钟',
      '1h': '近1小时',
      '1d': '近1天',
      '15d': '近15天',
      '6h': '近6小时',
      '24h': '近24小时',
      '7d': '近7天',
      '30d': '近30天',
      custom: '自定义'
    },
    customTimeRange: {
      startTime: '开始时间',
      endTime: '结束时间'
    }
  },
  settings: {
    customMenu: {
      moveUp: '上移',
      moveDown: '下移'
    },
    tabs: {
      features: '功能开关'
    }
  }
}
