import { useI18n } from 'vue-i18n'

const zh = {
  inputLabel: '请求 ID',
  placeholder: '请求 ID',
  search: '查找',
  clear: '清除',
  help: '粘贴完整的请求、客户端或上游 ID。',
  exactScope: '精确匹配，不限日期。',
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
  placeholder: 'Request ID',
  search: 'Find',
  clear: 'Clear',
  help: 'Paste a full request, client, or upstream ID.',
  exactScope: 'Exact match across all dates.',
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
