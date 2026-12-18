import { useI18n } from 'vue-i18n'
import type { Connection, Outcome } from './api'

const zh = {
  scope: '网关计时仅保留近 24 小时的样本，优先采集异常和零输出请求。未采样仍可查已有用量和错误记录。缺少记录不代表请求未发生。',
  signalNote: '零输出仅作排查线索，无法据此判定故障原因或客户端是否收到内容。',
  idSearch: '请求 ID 或上游 ID', upstreamOnly: '仅匹配上游 ID', account: '账号 ID', period: '查询时段',
  hour: '近 1 小时', hours: '近 {n} 小时', days: '近 {n} 天', search: '查询', errorSignal: '错误信号', zeroSignal: '零输出信号',
  invalidAccount: '账号 ID 应为正整数。', invalidId: '请提供完整的请求 ID，勿填写密钥或令牌。',
  invalidQuery: '查询条件无效，请核对 ID 和筛选范围。', loadFailed: '请求记录加载失败',
  refreshFailed: '刷新失败，当前显示上次查询的结果。', detailFailed: '请求详情加载失败',
  expired: '这条记录已过期或不存在，请关闭详情并重新查询。',
  empty: '没有匹配的记录', emptyHint: '可更换时段或清除部分筛选条件。未采集的请求可能没有记录。',
  truncated: '已达检索上限，结果可能不完整。请缩短时段或按完整 ID 查询。',
  page: '第 {page} 页', request: '请求', modelAccount: '模型 / 账号', outcome: '结束状态',
  signals: '观测信号', latency: '总耗时 / 首 Token', cost: '实际费用', details: '详情', detailTitle: '请求详情',
  requestId: '请求 ID', clientId: '客户端 ID', usageId: '用量请求 ID', upstreamId: '上游请求 ID',
  copyId: '复制{label}', missing: '未采集', recorded: '记录时间', started: '开始时间',
  stream: '流式', nonStream: '非流式', gatewayHttp: '网关 HTTP', upstreamHttp: '上游 HTTP',
  sampling: '网关计时仅保留近 24 小时的样本。', timeline: '请求时间线', timingNote: '各项独立计时，可能重叠。多次尝试时，转发计时取自末次尝试。',
  origins: '记录来源', source: { timing: '计时', usage: '用量', error: '错误' },
  status: { completed: '已完成', failed: '失败', incomplete: '未完成', canceled: '已取消', unknown: '未确认' },
  stage: {
    read_body: '读取请求体', auth: '鉴权', routing: '路由与调度', connect: '获取连接（含等待）',
    first_byte: '上游首字节', upstream: '上游请求', first_token: '网关首 Token', first_visible: '首次有效输出',
    forward: '转发传输', response: '响应处理', total: '总耗时'
  },
  billing: '计费记录', billingType: '计费方式', balance: '余额', subscription: '订阅',
  input: '输入 Token', output: '输出 Token', costNote: '费用取自用量记录，实际扣款需核对账本。',
  observed: '有', absent: '未观察到', attempts: '上游尝试', attempt: '第 {n} 次', partial: '保留 {shown} 次，共 {total} 次',
  events: '错误事件', noEvents: '暂无可展示的错误事件',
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
  scope: 'Gateway timing samples cover the last 24 hours, prioritizing errors and zero output. Unsampled requests can still have usage or error records. Missing data does not rule out a request.',
  signalNote: 'A zero-output signal alone cannot establish a cause or confirm what the client received.',
  idSearch: 'Request or upstream ID', upstreamOnly: 'Match upstream ID only', account: 'Account ID', period: 'Time range',
  hour: 'Last hour', hours: 'Last {n} hours', days: 'Last {n} days', search: 'Search', errorSignal: 'Error signal', zeroSignal: 'Zero-output signal',
  invalidAccount: 'Enter a positive integer for the account ID.', invalidId: 'Enter a complete request ID. Do not paste keys or tokens.',
  invalidQuery: 'Check the IDs and filter range.', loadFailed: 'Could not load request records',
  refreshFailed: 'Refresh failed. Showing the previous results.', detailFailed: 'Could not load request details',
  expired: 'The record has expired or no longer exists. Close the details and search again.',
  empty: 'No matching records', emptyHint: 'Try another time range or clear filters. Some requests may have no recorded data.',
  truncated: 'Search limit reached. Results may be incomplete. Narrow the time range or enter a full ID.',
  page: 'Page {page}', request: 'Request', modelAccount: 'Model / account', outcome: 'Final state',
  signals: 'Signals', latency: 'Total / first token', cost: 'Actual cost', details: 'Details', detailTitle: 'Request details',
  requestId: 'Request ID', clientId: 'Client request ID', usageId: 'Usage request ID', upstreamId: 'Upstream request ID',
  copyId: 'Copy {label}', missing: 'Not recorded', recorded: 'Recorded at', started: 'Started at',
  stream: 'Streaming', nonStream: 'Non-streaming', gatewayHttp: 'Gateway HTTP', upstreamHttp: 'Upstream HTTP',
  sampling: 'Gateway timing samples cover the last 24 hours.', timeline: 'Request timeline', timingNote: 'Measurements can overlap. Forwarding times reflect the last attempt.',
  origins: 'Record sources', source: { timing: 'Timing', usage: 'Usage', error: 'Error' },
  status: { completed: 'Completed', failed: 'Failed', incomplete: 'Incomplete', canceled: 'Canceled', unknown: 'Unconfirmed' },
  stage: {
    read_body: 'Read request body', auth: 'Authentication', routing: 'Routing and scheduling', connect: 'Connection (incl. wait)',
    first_byte: 'First upstream byte', upstream: 'Upstream request', first_token: 'First gateway token', first_visible: 'First visible output',
    forward: 'Forwarding', response: 'Response processing', total: 'Total duration'
  },
  billing: 'Billing record', billingType: 'Billing type', balance: 'Balance', subscription: 'Subscription',
  input: 'Input tokens', output: 'Output tokens', costNote: 'Cost comes from usage records. Check the ledger to verify deductions.',
  observed: 'Observed', absent: 'Not observed', attempts: 'Upstream attempts', attempt: 'Attempt {n}', partial: '{shown} of {total} retained',
  events: 'Error events', noEvents: 'No error events to display',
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

export function duration(ms: number | null) {
  return ms == null ? '—' : `${ms} ms`
}

export function actualCost(row: Connection) {
  if (row.actual_cost == null) return '—'
  return row.currency ? `${row.actual_cost} ${row.currency}` : row.actual_cost
}
