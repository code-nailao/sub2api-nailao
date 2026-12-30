export default {
  // API Keys
  keys: {
    title: 'API 密钥',
    description: '管理您的 API 密钥和访问令牌',
    endpoints: {
      title: 'API 端点',
      default: '默认',
      copied: '已复制',
      copiedHint: '已复制到剪贴板',
      clickToCopy: '点击可复制此端点',
      speedTest: '测速',
    },
    allGroups: '全部分组',
    allStatus: '全部状态',
    columnSettings: '列设置',
    columnAlwaysVisible: '该列固定显示，不可隐藏',
    createKey: '创建密钥',
    editKey: '编辑密钥',
    bulkEdit: {
      title: '批量编辑',
      selectedCount: '已选择 {count} 个密钥',
      selectKey: '选择密钥 {name}',
      clearSelection: '取消选择',
      hint: '勾选需要修改的字段，未勾选的字段保持原值。',
      limitHint: '输入 0 表示不限制；已用额度保持不变。',
      ipHint: '每行一个 IP 或 CIDR；留空将清空所选密钥的此项名单。',
      invalidLimit: '请输入大于或等于 0 的有效金额。',
      invalidExpiration: '请选择有效的过期时间，或勾选永久有效。',
      apply: '应用到 {count} 个密钥',
      success: '已更新 {count} 个密钥',
      partialFailure: '已更新 {success} 个密钥，{failed} 个失败',
      failureHint: '以下密钥更新失败，可修改设置后重试。再次提交只会更新失败的密钥。'
    },
    deleteKey: '删除密钥',
    deleteConfirmMessage: "确定要删除 '{name}' 吗？此操作无法撤销。",
    id: 'ID',
    currentConcurrency: '当前并发',
    noGroup: '无分组',
    searchGroup: '搜索分组...',
    noGroupFound: '未找到匹配的分组',
    created: '创建时间',
    importToCcSwitch: '导入到 CCS',
    enable: '启用',
    disable: '禁用',
    nameLabel: '名称',
    namePlaceholder: '我的 API 密钥',
    groupLabel: '分组',
    rateHint: {
      down: '倍率下调 {delta}',
      up: '倍率上调 {delta}',
      new: '新上线',
      newBadge: 'NEW'
    },
    routing: {
      label: '智能路由',
      providerHint: '切换厂商后，已选分组会保留。',
      choice: '可跨平台添加多个分组。优先使用原模型，不可用时仅匹配已配置的精确别名。',
      fallback: '新会话按倍率和近期表现择优，已有会话尽量复用原组。',
      billing: '按实际使用的分组计费。',
      primary: '主分组',
      others: '其他候选（{count}）',
      position: '第 {index} 组',
      addPrimary: '选择主分组',
      add: '选择候选分组',
      total: '含主组 {count} / {max}',
      done: '完成',
      drag: '拖动调整 {name} 的顺序，也可按 Alt + ↑ 或 ↓',
      up: '上移 {name}',
      down: '下移 {name}',
      remove: '移除 {name}',
      unavailable: '分组 #{id} 暂不可用',
      empty: '当前厂商暂无可添加的余额分组',
      minimum: '请选择至少 2 个余额分组。',
      order: '拖动手柄调整顺序。得分接近时，靠前的分组优先。',
      limit: '最多选择 {max} 个分组',
      duplicate: '请移除重复分组。',
      invalid: '请移除不可用的分组，仅支持已授权的余额分组。',
      incomplete: '路由信息不完整，请刷新密钥列表后再编辑。',
      denied: '部分分组不可用，请刷新密钥列表后重新选择。',
      edit: '在编辑密钥中修改智能路由',
      bulk: '所选密钥包含智能路由，请单独编辑分组。'
    },
    providerLabel: '厂商',
    providers: {
      anthropic: 'Anthropic',
      openai: 'OpenAI',
      domestic: '国产模型',
      other: '其他'
    },
    modelHub: {
      providerHint: '可选聚合模型分组。创建后点击「使用密钥」查看模型和接口。',
      hint: '本站密钥仅用于本站 API，调用费用从账户余额扣除。聚合模型分组不支持智能路由。',
      catalog: '从列表复制密钥，替换下方的 YOUR_API_KEY，即可查询本组可用模型。',
      video: '提交视频任务时请为每个新任务设置唯一的 Idempotency-Key。提交结果不明时，用原值查询任务，避免重复扣费。'
    },
    providerHints: {
      anthropic: '选择 Anthropic / Claude 的可用分组',
      openai: '选择 OpenAI / GPT 的可用分组',
      domestic: '包含 DeepSeek、Kimi、智谱 GLM、MiniMax',
      other: '包含 Gemini、Grok、Antigravity、OpenCode 和混合分组'
    },
    selectGroup: '选择分组',
    statusLabel: '状态',
    selectStatus: '选择状态',
    saving: '保存中...',
    noKeysYet: '暂无 API 密钥',
    createFirstKey: '创建您的第一个 API 密钥以开始使用 API。',
    keyCreatedSuccess: 'API 密钥创建成功',
    keyUpdatedSuccess: 'API 密钥更新成功',
    keyDeletedSuccess: 'API 密钥删除成功',
    keyEnabledSuccess: 'API 密钥已启用',
    keyDisabledSuccess: 'API 密钥已禁用',
    failedToLoad: '加载 API 密钥失败',
    failedToSave: '保存 API 密钥失败',
    failedToDelete: '删除 API 密钥失败',
    failedToUpdateStatus: '更新 API 密钥状态失败',
    clickToChangeGroup: '点击更换分组',
    groupChangedSuccess: '分组更换成功',
    failedToChangeGroup: '更换分组失败',
    groupRequired: '请选择分组',
    today: '今日',
    total: '近30天',
    quota: '额度',
    lastUsedAt: '上次使用时间',
    lastUsedIP: '最近使用 IP',
    useKey: '使用密钥',
    useKeyModal: {
      title: '使用 API 密钥',
      description: '将以下环境变量添加到您的终端配置文件或直接在终端中运行。',
      copy: '复制',
      copied: '已复制',
      note: '这些环境变量将在当前终端会话中生效。如需永久配置，请将其添加到 ~/.bashrc、~/.zshrc 或相应的配置文件中。',
      claudeSettingsHint: '用户级持久配置。此文件包含 API 密钥，请勿提交到项目仓库。',
      noGroupTitle: '请先分配分组',
      noGroupDescription:
        '此 API 密钥尚未分配分组，请先在密钥列表中点击分组列进行分配，然后才能查看使用配置。',
      openai: {
        description: '将以下配置文件添加到 Codex CLI 配置目录中。',
        authModeTitle: 'Codex 认证模式',
        authModeDescription: '配置默认启用实时联网搜索；API Key 模式支持 Codex 原生生图，旧版客户端可选择兼容模式。',
        authModeLegacy: '兼容模式',
        authModeApiKey: 'API Key 模式（推荐）',
        authModeApiKeyRestartNotice: '此配置包含 API 密钥，请勿共享或提交到仓库。保存后新建会话验证；若配置未加载，再重启 Codex。生图仍需分组权限、可用余额和上游支持。',
        configTomlHint: '请确保以下内容位于 config.toml 文件的开头部分',
        note: '请确保配置目录存在。macOS/Linux 用户可运行 mkdir -p ~/.codex 创建目录。',
        noteWindows:
          '按 Win+R，输入 %userprofile%\\.codex 打开配置目录。如目录不存在，请先手动创建。'
      },
      cliTabs: {
        claudeCode: 'Claude Code',
        geminiCli: 'Gemini CLI',
        codexCli: 'Codex CLI',
        codexCliWs: 'Codex CLI (WebSocket)',
        grokCli: 'Grok CLI',
        systemOne: 'System One',
        opencode: 'OpenCode'
      },
      typesafe: {
        description: '通过 TypeSafe 原生 System One 端点调用 Jev。',
        note: 'System One 不支持流式请求，也不兼容 Chat Completions、Responses、Claude Code 或 Codex 客户端。'
      },
      antigravity: {
        description: '为 Antigravity 分组配置 API 访问。请根据您使用的客户端选择对应的配置方式。',
        claudeCode: 'Claude Code',
        geminiCli: 'Gemini CLI',
        claudeNote:
          '这些环境变量将在当前终端会话中生效。如需永久配置，请将其添加到 ~/.bashrc、~/.zshrc 或相应的配置文件中。',
        geminiNote:
          '这些环境变量将在当前终端会话中生效。如需永久配置，请将其添加到 ~/.bashrc、~/.zshrc 或相应的配置文件中。'
      },
      gemini: {
        description:
          '将以下环境变量添加到您的终端配置文件或直接在终端中运行，以配置 Gemini CLI 访问。',
        modelComment: '如果你有 Gemini 3 权限可以填：gemini-3-pro-preview',
        note: '这些环境变量将在当前终端会话中生效。如需永久配置，请将其添加到 ~/.bashrc、~/.zshrc 或相应的配置文件中。'
      },
      grok: {
        description:
          '配置 Grok CLI、Claude Code、Codex 或 OpenCode，让请求通过当前 Sub2API Grok 分组发送。文本模型走 Responses；图片/视频使用 Imagine 模型 ID 与媒体端点。',
        claudeDescription: '配置 Claude Code，让 Messages API 请求通过当前 Sub2API Grok 分组发送。',
        codexDescription: '配置 Codex，让 Responses API 请求通过当前 Sub2API Grok 分组发送。',
        configTomlHint:
          '官方路径：~/.grok/config.toml（或 $GROK_HOME）。请填写 [endpoints]（models_base_url / models_list_url / xai_api_base_url / cli_chat_proxy_base_url）、[auth] preferred_method=api_key、[models]、[session]、[features] 图片/视频覆盖。优先 env_key，勿硬编码 api_key；文本模型必须 api_backend=responses。合并前备份，保存后运行 grok inspect。',
        codexConfigTomlHint:
          'Codex 官方：wire_api 仅支持 "responses"；优先 env_key，勿与 experimental_bearer_token 混用；非 OpenAI 网关默认 supports_websockets = false（Sub2API 仍可接客户端 WS 并桥接到 HTTP/SSE）。合并前备份 ~/.codex/config.toml。',
        note:
          '导出 GROK_MODELS_BASE_URL 与 XAI_API_KEY，将完整 config.toml（endpoints/auth/models/session/features）保存为 ~/.grok/config.toml，运行 grok inspect，再用 /model 选择 grok-4.5（编程场景可用 grok-build-0.1）。',
        noteWindows:
          '设置 GROK_MODELS_BASE_URL 与 XAI_API_KEY，将完整 config.toml 保存为 %USERPROFILE%\\.grok\\config.toml，运行 grok inspect，再用 /model 选择 grok-4.5（编程场景可用 grok-build-0.1）。',
        claudeNote:
          '二选一：终端环境变量仅当前会话；~/.claude/settings.json 可持久化。请勿把含 API Key 的文件提交到仓库。',
        codexNote:
          '导出 SUB2API_API_KEY，将 config.toml 保存到 ~/.codex（可用 mkdir -p ~/.codex）。优先 env_key，勿提交密钥。',
        codexNoteWindows:
          '设置 $env:SUB2API_API_KEY，将 config.toml 保存到 %USERPROFILE%\\.codex。优先 env_key，勿提交密钥。'
      },
      deepseek: {
        description: '通过当前 DeepSeek 分组配置 Claude Code、Codex 或 OpenCode。',
        codexDescription: '使用 API Key 配置 Codex，并通过当前 DeepSeek 分组发送请求。',
        codexConfigTomlHint: '保存 config.toml 后重启 Codex，客户端会加载远程目录。使用本地文件模式时，还需下载目录并保存到配置中的路径。',
        codexNote: '启动 Codex 前先导出 SUB2API_API_KEY。下载的目录只包含模型元数据，不包含 API Key。'
      },
      minimax: {
        description: '通过当前 MiniMax 分组配置 Claude Code、Codex 或 OpenCode。',
        codexDescription: '使用 API Key 配置 Codex，并通过当前 MiniMax 分组发送请求。',
        codexConfigTomlHint: '保存 config.toml 后重启 Codex，客户端会加载远程目录。使用本地文件模式时，还需下载目录并保存到配置中的路径。',
        codexNote: '启动 Codex 前先导出 SUB2API_API_KEY。下载的目录只包含模型元数据，不包含 API Key。'
      },
      composite: {
        description: '通过当前 Composite 路由分组配置受支持的客户端。',
        codexDescription: '使用 API Key 和当前 Composite 分组的完整模型目录配置 Codex。',
        codexConfigTomlHint: '保存 config.toml 后重启 Codex，客户端会加载远程目录。使用本地文件模式时，还需下载目录并保存到配置中的路径。',
        codexNote: '启动 Codex 前先导出 SUB2API_API_KEY；分组会根据目录中选中的模型路由请求。'
      },
      routedCodex: {
        description: '使用当前路由分组的完整模型目录配置 Codex。',
        configTomlHint: '保存 config.toml 后重启 Codex，客户端会加载远程目录。使用本地文件模式时，还需下载目录并保存到配置中的路径。',
        note: '启动 Codex 前先导出 SUB2API_API_KEY。下载的目录只包含模型元数据，不包含 API Key。'
      },
      codexModelCatalog: {
        mode: '目录来源',
        remote: '远程目录（Codex 0.156.0+）',
        local: '本地文件（旧版客户端）',
        oversized: '完整目录超过远程加载的 1 MiB 限制，已改为本地文件。请下载目录并保存到配置中的路径。',
        title: 'Codex 模型目录',
        description: 'Codex 会使用配置中的认证信息加载并刷新远程目录。使用本地文件模式时，请在下方获取目录并保存到配置中的路径。',
        fetch: '获取目录',
        retry: '重试',
        download: '下载目录',
        modelsCount: '已获取 {count} 个模型',
        errorDescription: '无法使用当前 API Key 获取模型目录。'
      },
      opencode: {
        title: 'OpenCode 配置示例',
        subtitle: 'opencode.json',
        hint: '配置文件路径：~/.config/opencode/opencode.json（或 opencode.jsonc），不存在需手动创建。可使用默认 provider（openai/anthropic/google）或自定义 provider_id。API Key 支持直接配置或通过客户端 /connect 命令配置。示例仅供参考，模型与选项可按需调整。'
      }
    },
    moreSettings: '更多设置',
    anthropicCacheTtl: {
      label: '缓存时长',
      hint: '关闭时不改写缓存时长；强制时按所选时长发送并计费。',
      inherit: '跟随全局设置',
      off: '关闭（不注入）',
      fiveMinutes: '强制 5 分钟',
      oneHour: '强制 1 小时'
    },
    customKeyLabel: '自定义密钥',
    customKeyPlaceholder: '输入自定义密钥（至少16个字符）',
    customKeyHint: '仅允许字母、数字、下划线和连字符，最少16个字符。',
    customKeyTooShort: '自定义密钥至少需要16个字符',
    customKeyInvalidChars: '自定义密钥只能包含字母、数字、下划线和连字符',
    customKeyRequired: '请输入自定义密钥',
    ipRestriction: 'IP 限制',
    ipWhitelist: 'IP 白名单',
    ipWhitelistPlaceholder: '192.168.1.100\n10.0.0.0/8',
    ipWhitelistHint: '每行一个 IP 或 CIDR，设置后仅允许这些 IP 使用此密钥',
    ipBlacklist: 'IP 黑名单',
    ipBlacklistPlaceholder: '1.2.3.4\n5.6.0.0/16',
    ipBlacklistHint: '每行一个 IP 或 CIDR，这些 IP 将被禁止使用此密钥',
    ipRestrictionEnabled: '已配置 IP 限制',
    ccSwitchNotInstalled:
      'CC-Switch 未安装或协议处理程序未注册。请先安装 CC-Switch 或手动复制 API 密钥。',
    ccsClientSelect: {
      title: '选择客户端',
      description: '请选择您要导入到 CC-Switch 的客户端类型：',
      transportTitle: '选择 Codex 传输方式',
      codexHttp: 'Codex CLI (HTTP)',
      codexHttpDesc: '使用 HTTP 流式传输',
      codexWebSocket: 'Codex CLI (WebSocket)',
      codexWebSocketDesc: '需要网关及所用反向代理支持 WebSocket',
      claudeCode: 'Claude Code',
      claudeCodeDesc: '导入为 Claude Code 配置',
      geminiCli: 'Gemini CLI',
      geminiCliDesc: '导入为 Gemini CLI 配置'
    },

    // 配额和有效期
    quotaLimit: '额度限制',
    quotaAmount: '额度金额 (USD)',
    quotaAmountPlaceholder: '输入 USD 额度限制',
    quotaAmountHint: '设置此密钥可消费的最大金额。0 = 无限制。',
    quotaUsed: '已用额度',
    reset: '重置',
    resetQuotaUsed: '将已用额度重置为 0',
    resetQuotaTitle: '确认重置额度',
    resetQuotaConfirmMessage: '确定要将密钥 "{name}" 的已用额度（${used}）重置为 0 吗？此操作不可撤销。',
    quotaResetSuccess: '额度重置成功',
    failedToResetQuota: '重置额度失败',
    rateLimitColumn: '速率限制',
    rateLimitSection: '速率限制',
    resetUsage: '重置',
    rateLimit5h: '5小时限额 (USD)',
    rateLimit1d: '日限额 (USD)',
    rateLimit7d: '7天限额 (USD)',
    rateLimitHint: '设置此密钥在指定时间窗口内的最大消费额。0 = 无限制。',
    rateLimitUsage: '速率限制用量',
    resetRateLimitUsage: '重置速率限制用量',
    resetRateLimitTitle: '确认重置速率限制',
    resetRateLimitConfirmMessage: '确定要重置密钥 "{name}" 的速率限制用量吗？所有时间窗口的已用额度将归零。此操作不可撤销。',
    rateLimitResetSuccess: '速率限制已重置',
    failedToResetRateLimit: '重置速率限制失败',
    resetNow: '即将重置',
    expiration: '密钥有效期',
    expiresInDays: '{days} 天',
    extendDays: '+{days} 天',
    customDate: '自定义',
    expirationDate: '过期时间',
    expirationDateHint: '选择此 API 密钥的过期时间。',
    currentExpiration: '当前过期时间',
    expiresAt: '过期时间',
    noExpiration: '永久有效'
  }
}
