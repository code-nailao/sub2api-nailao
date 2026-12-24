import { useI18n } from 'vue-i18n'

const zh = {
  inputLabel: '请求 ID',
  placeholder: '输入或粘贴 ID',
  examples: 'X-Request-Id / X-Client-Request-Id / msg_…',
  search: '查找',
  clear: '清除',
  help: '完整 ID 或 =ID 只查本人当前筛选内的用量。^前缀至少 8 位，日期最多 7 天。粘贴或按回车查询。',
  adminHelp: '完整 ID 或 =ID 跨日期查找，含上游 ID，暂停其他筛选。^前缀至少 8 位，沿用筛选，日期最多 7 天。粘贴或按回车查询。',
  exactScope: '精确匹配，不限日期。已暂停其他筛选，清除后恢复。',
  shortPrefix: '前缀至少 8 位，不含 client: 或 local:。',
  prefixRange: '前缀查询最多覆盖 7 个自然日，请调整上方日期。',
  tooBroad: '匹配超过 1,000 条，请补全 ID 或缩小日期范围。',
  filtered: '已应用「{id}」，与当前筛选取交集。仅影响用量明细和导出，上方统计不变。',
  noPersonalMatch: '当前筛选下没有匹配的本人记录，请核对请求 ID 和日期。',
  linkedLoading: '正在查找关联用量…',
  linkedFound: '已定位到关联用量',
  linkedScope: '按用量明细 ID 查找。',
  invalidRequestId: '请输入完整的请求 ID，勿填写密钥或令牌。',
  invalidUsageLogId: '链接中的用量明细 ID 无效。',
  noMatch: '没有匹配的用量记录',
  noMatchHint: '可在连接诊断中查找错误和采样记录。'
}

const en: typeof zh = {
  inputLabel: 'Request ID',
  placeholder: 'Enter or paste ID',
  examples: 'X-Request-Id / X-Client-Request-Id / msg_…',
  search: 'Find',
  clear: 'Clear',
  help: 'Use a full ID or =ID for your records. ^prefix needs 8+ characters and up to 7 days. Paste or press Enter to search.',
  adminHelp: 'Full ID or =ID searches all dates and pauses other filters. ^prefix uses the filters, 8+ characters and up to 7 days. Paste or press Enter.',
  exactScope: 'Exact match across all dates. Clear to restore paused filters.',
  shortPrefix: 'Enter at least 8 characters after ^, excluding client: or local:.',
  prefixRange: 'Select a range of up to 7 calendar days for prefix searches.',
  tooBroad: 'Over 1,000 matches. Enter more characters or narrow the dates.',
  filtered: 'Applied “{id}” with current filters to usage rows and exports only. Charts are unchanged.',
  noPersonalMatch: 'No matching usage of yours. Check the request ID and date range.',
  linkedLoading: 'Finding linked usage…',
  linkedFound: 'Linked usage record found',
  linkedScope: 'Exact lookup by usage log ID.',
  invalidRequestId: 'Enter a full request ID. API keys and tokens are invalid.',
  invalidUsageLogId: 'The usage log ID in this link is invalid.',
  noMatch: 'No matching usage records',
  noMatchHint: 'Check connection diagnostics for errors and sampled requests.'
}

export function useUsageLookupText() {
  return useI18n({ useScope: 'local', messages: { zh, en } })
}
