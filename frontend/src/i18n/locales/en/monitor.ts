import channelMonitorV2 from './channelMonitorV2'
import quota from './quota'

export default {
  ...channelMonitorV2,
  ...quota,

  // Shared keys for channel monitor (admin + user views)
  monitorCommon: {
    status: {
      operational: 'Operational',
      degraded: 'Degraded',
      failed: 'Failed',
      error: 'Error',
      unknown: '-'
    },
    providers: {
      openai: 'OpenAI',
      anthropic: 'Anthropic',
      gemini: 'Gemini',
      grok: 'Grok',
      antigravity: 'Antigravity',
      kimi: 'Kimi',
      zhipu: 'Zhipu GLM',
      deepseek: 'DeepSeek',
      minimax: 'MiniMax',
      opencode_go: 'OpenCode',
      ollama_cloud: 'Ollama Cloud'
    },
    // Check modes (how a monitor performs its checks)
    checkMode: {
      probe: 'Probe',
      quota: 'Quota',
      quota_probe: 'Probe + Quota'
    },
    // Quota snapshot rendering (MonitorQuotaView, shared by admin + user views)
    quota: {
      unavailable: 'Quota unavailable',
      windows: {
        '5h': '5h',
        '7d': '7d',
        '7dSonnet': '7d Sonnet',
        '7dFable': '7d Fable',
        weekly: 'Weekly',
        monthly: 'Monthly',
        daily: 'Daily',
        '30d': '30d',
        total: 'Total'
      },
      labels: {
        requests: 'Requests',
        tokens: 'Tokens',
        shared: 'Shared',
        pro: 'Pro',
        flash: 'Flash'
      }
    },
    extraModelsHeader: 'Extra Models',
    extraModelsEmpty: 'No extra models',
    latencyEmpty: '-',
    availabilityPrefix: 'Availability',
    dialogLatency: 'Dialog Latency',
    endpointPing: 'Endpoint PING',
    history60pts: 'HISTORY ({n} PTS)',
    nextUpdateIn: 'NEXT UPDATE IN {n}s',
    past: 'PAST',
    now: 'NOW',
    maintenancePaused: 'Maintenance · timeline paused',
    extraModelsCount: '+ {n} models',
    pollEvery: '{n}s polling',
    updatedAt: 'Updated {time}',
    relativeSecondsAgo: '{n}s ago',
    relativeMinutesAgo: '{n}m ago',
    relativeHoursAgo: '{n}h ago',
    relativeDaysAgo: '{n}d ago'
  },

  // Channel Status (user-facing read-only view)
  channelStatus: {
    title: 'Channel Status',
    description: 'Inspect channel availability, latency and recent status',
    searchPlaceholder: 'Search channels...',
    allProviders: 'All Providers',
    loadError: 'Failed to load channel status',
    detailLoadError: 'Failed to load channel detail',
    detailTitle: 'Channel Detail',
    closeDetail: 'Close',
    windowTab: {
      '7d': '7 days',
      '15d': '15 days',
      '30d': '30 days'
    },
    overall: {
      operational: 'OPERATIONAL',
      degraded: 'DEGRADED',
      unavailable: 'UNAVAILABLE'
    },
    columns: {
      name: 'Name',
      provider: 'Provider',
      groupName: 'Group',
      primaryModel: 'Primary Model',
      availability7d: '7d Availability',
      latency: 'Latency (ms)'
    },
    detailColumns: {
      model: 'Model',
      latestStatus: 'Latest Status',
      latestLatency: 'Latest Latency (ms)',
      availability7d: '7d Availability',
      availability15d: '15d Availability',
      availability30d: '30d Availability',
      avgLatency7d: '7d Avg Latency (ms)'
    },
    empty: {
      title: 'No channels available',
      description: 'No monitored channels have been configured yet.'
    }
  }
}
