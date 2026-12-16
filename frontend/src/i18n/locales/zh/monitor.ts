import channelMonitorV2 from './channelMonitorV2'
import quota from './quota'

export default {
  ...channelMonitorV2,
  ...quota,

  // Shared keys for channel monitor (admin + user views)
  monitorCommon: {
    status: {
      operational: '正常',
      degraded: '降级',
      failed: '失败',
      error: '错误',
      unknown: '-'
    },
    providers: {
      openai: 'OpenAI',
      anthropic: 'Anthropic',
      gemini: 'Gemini',
      grok: 'Grok',
      antigravity: 'Antigravity',
      kimi: 'Kimi',
      zhipu: '智谱 GLM',
      deepseek: 'DeepSeek',
      minimax: 'MiniMax',
      opencode_go: 'OpenCode',
      ollama_cloud: 'Ollama Cloud'
    },
    // 检查模式（监控条目的工作方式）
    checkMode: {
      probe: '探活',
      quota: '配额',
      quota_probe: '探活 + 配额'
    },
    // 配额快照展示（MonitorQuotaView，管理端与用户端共用）
    quota: {
      unavailable: '配额信息不可用',
      windows: {
        '5h': '5 小时',
        '7d': '7 天',
        '7dSonnet': '7 天 Sonnet',
        '7dFable': '7 天 Fable',
        weekly: '周',
        monthly: '月',
        daily: '日',
        '30d': '30 天',
        total: '总量'
      },
      labels: {
        requests: '请求',
        tokens: 'Token',
        shared: '共享',
        pro: 'Pro',
        flash: 'Flash'
      }
    },
    extraModelsHeader: '附加模型',
    extraModelsEmpty: '无附加模型',
    latencyEmpty: '-',
    availabilityPrefix: '可用性',
    dialogLatency: '对话延迟',
    endpointPing: '端点 PING',
    history60pts: '近 {n} 次记录',
    nextUpdateIn: '{n}s 后刷新',
    past: 'PAST',
    now: 'NOW',
    maintenancePaused: '维护中 · 已暂停时间线采集',
    extraModelsCount: '+ {n} 模型',
    pollEvery: '{n}s 轮询',
    updatedAt: '更新于 {time}',
    relativeSecondsAgo: '{n} 秒前',
    relativeMinutesAgo: '{n} 分钟前',
    relativeHoursAgo: '{n} 小时前',
    relativeDaysAgo: '{n} 天前'
  },

  // Channel Status (user-facing read-only view)
  channelStatus: {
    title: '渠道状态',
    description: '查看渠道可用性、延迟和近期状态',
    searchPlaceholder: '搜索渠道...',
    allProviders: '全部供应商',
    loadError: '加载渠道状态失败',
    detailLoadError: '加载渠道详情失败',
    detailTitle: '渠道详情',
    closeDetail: '关闭',
    windowTab: {
      '7d': '7 天',
      '15d': '15 天',
      '30d': '30 天'
    },
    overall: {
      operational: 'OPERATIONAL',
      degraded: 'DEGRADED',
      unavailable: 'UNAVAILABLE'
    },
    columns: {
      name: '名称',
      provider: '供应商',
      groupName: '分组',
      primaryModel: '主模型',
      availability7d: '7 天可用率',
      latency: '延迟 (ms)'
    },
    detailColumns: {
      model: '模型',
      latestStatus: '最新状态',
      latestLatency: '最新延迟 (ms)',
      availability7d: '7 天可用率',
      availability15d: '15 天可用率',
      availability30d: '30 天可用率',
      avgLatency7d: '7 天平均延迟 (ms)'
    },
    empty: {
      title: '暂无可显示的渠道',
      description: '管理员尚未配置可监控的渠道。'
    }
  }
}
