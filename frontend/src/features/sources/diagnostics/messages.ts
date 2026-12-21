import { useI18n } from 'vue-i18n'
import type { Connection, Outcome } from './api'

const zh = {
  scope: '网关样本仅覆盖 HTTP POST Responses（含 compact）。',
  retention: '最长保留 {n} 小时。',
  sampleLimits: '未采样仍可查已有用量和错误记录。',
  collectionSettings: '采集设置', sampledOnly: '仅网关样本', slowOnly: '慢首响应样本',
  slowFilterNote: '按样本采集时的首响应阈值筛选。', slowSignal: '慢首响应',
  retrySignal: '重试', retryCount: '重试 · {n} 次尝试',
  idSearch: '请求 ID 或上游 ID', upstreamOnly: '仅匹配上游 ID', account: '账号 ID', period: '查询时段',
  hour: '近 1 小时', hours: '近 {n} 小时', days: '近 {n} 天', search: '查询', errorSignal: '错误信号', zeroSignal: '零输出信号',
  invalidAccount: '账号 ID 应为正整数。', invalidId: '请提供完整的请求 ID，勿填写密钥或令牌。',
  accountSearch: '账号名称或 ID', selectAccount: '请选择匹配的账号，或输入正整数 ID。',
  matchingAccounts: '匹配的账号', noMatchingAccounts: '没有匹配的账号', accountSearchFailed: '账号搜索失败，请修改关键词重试。',
  group: '分组', allGroups: '全部分组', actualGroup: '实际分组',
  invalidGroup: '链接中的分组 ID 无效，请重新选择分组。', groupLoadFailed: '分组选项加载失败。',
  invalidQuery: '查询条件无效，请核对 ID 和筛选范围。', loadFailed: '请求记录加载失败',
  refreshFailed: '刷新失败，当前显示上次查询的结果。', detailFailed: '请求详情加载失败',
  expired: '这条记录已过期或不存在，请关闭详情并重新查询。',
  empty: '没有匹配的记录', emptyHint: '可更换时段或清除部分筛选条件。未采集的请求可能没有记录。',
  truncated: '已达检索上限，结果可能不完整。请缩短时段或按完整 ID 查询。',
  page: '第 {page} 页', request: '请求', modelAccount: '模型 / 账号', outcome: '结束状态',
  timingCoverage: '计时覆盖', latency: '耗时', cost: '实际费用', details: '详情', detailTitle: '请求详情',
  gatewayTotal: '网关总耗时', forwardTotal: '转发总耗时', totalDuration: '总耗时',
  coverage: { full: '完整计时', partial: '部分计时', usage: '仅用量', legacy: '网关样本', noTiming: '无网关计时' },
  sampleReason: '留样原因',
  reason: {
    normal: '常规采样', slow: '慢首响应', critical: '超慢首响应', error: '错误', retry: '重试',
    disconnect: '断开连接', zero: '零输出', focus: '专项采集'
  },
  requestId: '请求 ID', clientId: '客户端 ID', usageId: '用量请求 ID', upstreamId: '上游请求 ID',
  copyId: '复制{label}', recorded: '记录时间', started: '开始时间',
  stream: '流式', nonStream: '非流式', gatewayHttp: '网关 HTTP', upstreamHttp: '上游 HTTP',
  timeline: '阶段计时', explore: '悬停或轻触查看明细', independent: '独立',
  timingNote: '独立读数可能与其他阶段重叠，不计入占比。',
  explain: {
    before_forward: '从网关收到请求到首次转发，包括调度和其他前置处理。',
    before_routing: '首次转发前除调度外的处理时间。读取请求体和鉴权可能重叠。',
    routing: '从开始调度到首次选定账号，包含槽位等待和资格校验。',
    prior: '末次尝试之前的耗时，包含此前的转发、重试等待或重新选取账号。',
    before_dispatch: '从本次尝试开始到调用 HTTP 客户端，包含本地请求准备。',
    connection: '从请求连接到取得可用连接，包含连接池等待，不一定新建了连接。',
    wait_byte: '发起上游请求后等到首字节的时间，扣除了单列的连接耗时。首字节可能只是响应头。',
    wait_semantic: '从上一观测点到首个非元数据事件。事件可能是推理或工具调用，并非用户看到的文字。',
    wait_visible: '从上一观测点到网关首次识别出文字、工具调用等有效输出。',
    wait_first: '从开始转发到记录首响应。仅凭用量无法拆分上游连接、等待或缓冲。',
    after_first: '转发总耗时减去首响应耗时，不是模型生成全部内容的时间。',
    after_byte: '从收到上游首字节到转发结束。没有足够证据进一步拆分。',
    after_visible: '首次有效输出之后到本轮转发结束，包括后续生成等待和转发处理。',
    after_semantic: '从首次语义事件到本轮转发结束，没有独立的有效输出时间。',
    after_forward: '末轮转发结束后，到网关完成本次请求的时间。'
  },
  reading: {
    read_body: '网关读取请求体所用时间。', auth: '从网关入口到鉴权结束的时间。',
    routing: '路由、账号选择和等待的合计读数。', connect: '连接获取耗时，包含连接池等待。',
    first_byte: '从上游调用开始至收到首字节，包含连接时间。', upstream: '从上游调用开始至返回响应头或调用出错。',
    first_token: '转发服务按当时的首响应设置记录的时间。', semantic: '本轮转发开始到首次非元数据事件。',
    first_visible: '本轮转发开始到网关首次识别出有效输出。', forward: '转发开始到本轮转发结束。',
    response: '响应处理的估算值，可能包含等待和传输。', total: '当前来源记录的总时长。'
  },
  observedMilestones: '首语义事件与有效输出从本轮转发开始计时，不代表客户端接收时间。',
  usageNote: '仅有用量记录，无法区分连接、调度和上游等待。首响应不代表客户端已收到内容。',
  usageIntervals: '分布取自用量记录，仅覆盖转发过程。',
  longestInterval: '主要耗时：{phase}',
  interval: {
    before_forward: '转发前（含调度）', before_dispatch: '发起上游请求前', connection: '获取连接',
    wait_byte: '等待上游首字节', wait_semantic: '等待首语义事件', wait_visible: '等待有效输出',
    wait_first: '等待首响应（TTFT）', after_first: '首响应至转发结束', after_visible: '有效输出后转发',
    after_semantic: '首语义后转发', after_forward: '网关收尾',
    before_routing: '其他前置处理', routing: '路由与调度', prior: '此前尝试与改派', after_byte: '首字节后的转发'
  },
  origins: '记录来源', source: { timing: '计时', usage: '用量', error: '错误' },
  status: { completed: '已完成', failed: '失败', incomplete: '未完成', canceled: '已取消', unknown: '未确认' },
  stage: {
    read_body: '读取请求体', auth: '鉴权', routing: '路由与调度', connect: '获取连接（含等待）',
    first_byte: '上游调用至首字节', upstream: '上游调用至返回', first_token: '首响应（TTFT）',
    semantic: '首语义事件', first_visible: '首次有效输出', forward: '转发总耗时', response: '响应处理（估算）', total: '总耗时'
  },
  billingType: '计费方式', balance: '余额', subscription: '订阅',
  summary: '调用摘要', model: '模型', user: '用户', displayName: '显示名', email: '邮箱', upstreamAccount: '上游账号',
  tokenUsage: 'Token 用量', input: '输入 Token', output: '输出 Token', cacheRead: '缓存读取', cacheWrite: '缓存写入',
  inputCount: '入 {n}', outputCount: '出 {n}',
  viewUsage: '查看使用记录', unlinkedUsage: '未能确认对应的使用记录。',
  showFullValue: '查看完整{label}',
  attempts: '上游尝试', attempt: '第 {n} 次', retainedAttempts: '保留 {shown} 次，共 {total} 次',
  events: '错误事件',
  phase: {
    request: '请求', auth: '鉴权', account_auth: '账号鉴权', routing: '调度', upstream: '上游',
    network: '网络', internal: '内部处理', response_validation: '响应校验'
  },
  kind: {
    invalid_request_error: '请求无效', authentication_error: '鉴权错误', permission_error: '权限错误',
    model_not_found: '未找到模型', service_unavailable: '服务不可用', rate_limit_error: '触发限流',
    billing_error: '计费错误', subscription_error: '订阅错误', upstream_error: '上游错误',
    overloaded_error: '服务过载', service_unavailable_error: '服务不可用', api_error: '接口错误',
    not_found_error: '未找到资源', forbidden_error: '拒绝访问', http_error: 'HTTP 错误',
    request_error: '请求错误', retry_exhausted: '重试次数已用尽', failover: '故障转移', retry: '重试'
  }
}

const en: typeof zh = {
  scope: 'Gateway samples cover HTTP POST Responses, including compact.',
  retention: 'Samples are retained for up to {n} hours.',
  sampleLimits: 'Sampling limits apply. Unsampled requests can still have usage or error records.',
  collectionSettings: 'Collection settings', sampledOnly: 'Gateway samples only', slowOnly: 'Slow first response',
  slowFilterNote: 'Uses the first-response threshold in effect at capture.', slowSignal: 'Slow first response',
  retrySignal: 'Retry', retryCount: 'Retried · {n} attempts',
  idSearch: 'Request or upstream ID', upstreamOnly: 'Match upstream ID only', account: 'Account ID', period: 'Time range',
  hour: 'Last hour', hours: 'Last {n} hours', days: 'Last {n} days', search: 'Search', errorSignal: 'Error signal', zeroSignal: 'Zero-output signal',
  invalidAccount: 'Enter a positive integer for the account ID.', invalidId: 'Enter a complete request ID. Do not paste keys or tokens.',
  accountSearch: 'Account name or ID', selectAccount: 'Select a matching account or enter a positive integer ID.',
  matchingAccounts: 'Matching accounts', noMatchingAccounts: 'No matching accounts', accountSearchFailed: 'Could not search accounts. Edit the search to try again.',
  group: 'Group', allGroups: 'All groups', actualGroup: 'Actual group',
  invalidGroup: 'The link contains an invalid group ID. Select a group again.', groupLoadFailed: 'Could not load groups.',
  invalidQuery: 'Check the IDs and filter range.', loadFailed: 'Could not load request records',
  refreshFailed: 'Refresh failed. Showing the previous results.', detailFailed: 'Could not load request details',
  expired: 'The record has expired or no longer exists. Close the details and search again.',
  empty: 'No matching records', emptyHint: 'Try another time range or clear filters. Some requests may have no recorded data.',
  truncated: 'Search limit reached. Results may be incomplete. Narrow the time range or enter a full ID.',
  page: 'Page {page}', request: 'Request', modelAccount: 'Model / account', outcome: 'Final state',
  timingCoverage: 'Timing coverage', latency: 'Timing', cost: 'Actual cost', details: 'Details', detailTitle: 'Request details',
  gatewayTotal: 'Gateway total', forwardTotal: 'Forwarding total', totalDuration: 'Total duration',
  coverage: { full: 'Full timing', partial: 'Partial timing', usage: 'Usage only', legacy: 'Gateway sample', noTiming: 'No gateway timing' },
  sampleReason: 'Sample reason',
  reason: {
    normal: 'Routine sampling', slow: 'Slow first response', critical: 'Very slow start', error: 'Error', retry: 'Retry',
    disconnect: 'Disconnect', zero: 'Zero output', focus: 'Focused collection'
  },
  requestId: 'Request ID', clientId: 'Client request ID', usageId: 'Usage request ID', upstreamId: 'Upstream request ID',
  copyId: 'Copy {label}', recorded: 'Recorded at', started: 'Started at',
  stream: 'Streaming', nonStream: 'Non-streaming', gatewayHttp: 'Gateway HTTP', upstreamHttp: 'Upstream HTTP',
  timeline: 'Stage measurements', explore: 'Hover or tap for details', independent: 'Raw',
  timingNote: 'Raw readings can overlap. They are excluded from the percentages.',
  explain: {
    before_forward: 'Time from gateway entry to the first forward, including scheduling and other preparation.',
    before_routing: 'Preparation excluding scheduling. Body reading and authentication can overlap.',
    routing: 'First account selection, including capacity waits and eligibility checks.',
    prior: 'Earlier attempts, including forwarding, retry delays and account reselection.',
    before_dispatch: 'Local preparation from the start of this attempt until the HTTP call.',
    connection: 'Time to obtain a usable connection, including pool waits. Connections can be reused.',
    wait_byte: 'Time to first upstream byte, excluding separately listed connection time. This may only be a header.',
    wait_semantic: 'Time from the previous observation to the first non-metadata event. This may be reasoning or tool activity.',
    wait_visible: 'Time from the previous observation until the gateway saw effective output such as text or a tool call.',
    wait_first: 'Time to first response from forwarding start. Usage alone cannot separate connection, waiting and buffering.',
    after_first: 'Forwarding duration minus TTFT, not the time to generate the entire response.',
    after_byte: 'Time from the first upstream byte until forwarding ended. More detailed evidence is unavailable.',
    after_visible: 'Time after the first effective output, including further generation waits and forwarding.',
    after_semantic: 'Time after the first semantic event. No separate effective output time was observed.',
    after_forward: 'Time from the end of the final forwarding round to gateway completion.'
  },
  reading: {
    read_body: 'Time the gateway spent reading the request body.', auth: 'Time until authentication finished.',
    routing: 'Routing, account selection and waiting.', connect: 'Time to acquire a connection, including pool wait.',
    first_byte: 'Upstream call to first byte, including connection time.', upstream: 'Upstream call to response headers or an error.',
    first_token: 'First response measured under the configured TTFT mode.', semantic: 'Time to the first non-metadata event in this forwarding round.',
    first_visible: 'Time until the gateway observed effective output in this round.', forward: 'Total time for this forwarding round.',
    response: 'Estimated processing duration, possibly including waiting and transfer.', total: 'Total duration recorded by this source.'
  },
  observedMilestones: 'Semantic and effective output times start at the last forwarding round. They do not confirm client receipt.',
  usageNote: 'Only usage data is available. Connection, scheduling and upstream delays cannot be separated. TTFT does not confirm client receipt.',
  usageIntervals: 'The breakdown uses usage records and covers forwarding only.',
  longestInterval: 'Longest interval: {phase}',
  interval: {
    before_forward: 'Before forwarding (incl. scheduling)', before_dispatch: 'Before sending the upstream request', connection: 'Connection acquisition (incl. wait)',
    wait_byte: 'Wait for first upstream byte', wait_semantic: 'Wait for semantic event', wait_visible: 'Wait for effective output',
    wait_first: 'Wait for first response (TTFT)', after_first: 'First response to end of forwarding',
    after_visible: 'After effective output', after_semantic: 'After semantic event',
    after_forward: 'Gateway finalization',
    before_routing: 'Other pre-forwarding work', routing: 'Routing and scheduling',
    prior: 'Earlier attempts and failover', after_byte: 'Forwarding after first byte'
  },
  origins: 'Record sources', source: { timing: 'Timing', usage: 'Usage', error: 'Error' },
  status: { completed: 'Completed', failed: 'Failed', incomplete: 'Incomplete', canceled: 'Canceled', unknown: 'Unconfirmed' },
  stage: {
    read_body: 'Read request body', auth: 'Authentication', routing: 'Routing and scheduling', connect: 'Connection (incl. wait)',
    first_byte: 'Upstream call to first byte', upstream: 'Upstream call to return', first_token: 'First response (TTFT)',
    semantic: 'First semantic event', first_visible: 'First effective output', forward: 'Forwarding total', response: 'Response processing (estimate)', total: 'Total duration'
  },
  billingType: 'Billing type', balance: 'Balance', subscription: 'Subscription',
  summary: 'Call summary', model: 'Model', user: 'User', displayName: 'Display name', email: 'Email', upstreamAccount: 'Upstream account',
  tokenUsage: 'Token usage', input: 'Input tokens', output: 'Output tokens', cacheRead: 'Cache read', cacheWrite: 'Cache write',
  inputCount: 'In {n}', outputCount: 'Out {n}',
  viewUsage: 'View usage record', unlinkedUsage: 'No confirmed usage record is linked.',
  showFullValue: 'Show full {label}',
  attempts: 'Upstream attempts', attempt: 'Attempt {n}', retainedAttempts: '{shown} of {total} retained',
  events: 'Error events',
  phase: {
    request: 'Request', auth: 'Authentication', account_auth: 'Account authentication', routing: 'Routing', upstream: 'Upstream',
    network: 'Network', internal: 'Internal processing', response_validation: 'Response validation'
  },
  kind: {
    invalid_request_error: 'Invalid request', authentication_error: 'Authentication error', permission_error: 'Permission error',
    model_not_found: 'Model not found', service_unavailable: 'Service unavailable', rate_limit_error: 'Rate limit',
    billing_error: 'Billing error', subscription_error: 'Subscription error', upstream_error: 'Upstream error',
    overloaded_error: 'Overloaded', service_unavailable_error: 'Service unavailable', api_error: 'API error',
    not_found_error: 'Resource not found', forbidden_error: 'Access denied', http_error: 'HTTP error',
    request_error: 'Request error', retry_exhausted: 'Retries exhausted', failover: 'Failover', retry: 'Retry'
  }
}

export function useDiagnosticText() {
  return useI18n({ useScope: 'local', messages: { zh, en } })
}

export const outcomeClass: Record<Outcome, string> = {
  completed: 'badge-success', failed: 'badge-danger', canceled: 'badge-gray',
  incomplete: 'badge-warning', unknown: 'badge-gray'
}

const seconds = new Intl.NumberFormat('en', { useGrouping: false, maximumFractionDigits: 3 })
const tokenCount = new Intl.NumberFormat('en')

export function formatTokenCount(value: number) {
  return tokenCount.format(value)
}

export function coverageLabel(row: Connection) {
  if (row.coverage === 'usage' && !row.sources.includes('usage')) return 'coverage.noTiming'
  if (row.coverage) return `coverage.${row.coverage}`
  if (row.sources.includes('timing')) return 'coverage.legacy'
  if (row.sources.includes('usage')) return 'coverage.usage'
}

export function totalTiming(row: Connection) {
  if (row.gateway_ms != null) return { label: 'gatewayTotal', ms: row.gateway_ms }
  if (row.forward_ms != null) return { label: 'forwardTotal', ms: row.forward_ms }
  if (row.total_ms == null) return undefined
  const usageOnly = row.sources.includes('usage') && !row.sources.includes('timing')
  return { label: usageOnly ? 'forwardTotal' : 'totalDuration', ms: row.total_ms }
}

export function firstTiming(row: Connection) {
  if (row.first_token_ms != null) return { label: 'stage.first_token', ms: row.first_token_ms }
  if (row.semantic_ms != null) return { label: 'stage.semantic', ms: row.semantic_ms }
  if (row.first_visible_ms != null) return { label: 'stage.first_visible', ms: row.first_visible_ms }
}

export function duration(ms: number | null) {
  if (ms == null) return ''
  return ms < 1000 ? `${ms} ms` : `${seconds.format(ms / 1000)} s`
}

export function actualCost(row: Connection, compact = false) {
  if (!row.actual_cost?.trim()) return undefined
  const value = compact && /^-?\d+\.\d+$/.test(row.actual_cost)
    ? row.actual_cost.replace(/0+$/, '').replace(/\.$/, '')
    : row.actual_cost
  return row.currency ? `${value} ${row.currency}` : value
}
