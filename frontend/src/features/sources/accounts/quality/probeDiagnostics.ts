// Do not render arbitrary upstream messages, payloads, IDs or unrecognized codes.
const reasons = {
  not_sent: ['请求发送前已取消', 'Canceled before dispatch'],
  terminal_status_conflict: ['结束事件与响应状态冲突', 'Terminal event conflicts with response status'],
  response_failed: ['上游返回失败事件', 'Upstream returned a failed event'],
  upstream_error: ['上游在流中报告错误', 'Upstream stream error'],
  upstream_incomplete: ['上游明确结束，回答未完成', 'Upstream ended without a complete answer'],
  invalid_response: ['响应未通过格式校验', 'Response validation failed'],
  unexpected_content_type: ['上游未返回预期的事件流', 'Expected a streaming response'],
  invalid_event_json: ['流事件不是有效 JSON', 'Invalid event JSON'],
  invalid_sse: ['事件流分帧异常', 'Invalid event framing'],
  event_type_conflict: ['事件名称与数据类型不一致', 'Conflicting event types'],
  conflicting_fields: ['事件包含相互冲突的字段', 'Conflicting event fields'],
  response_id_conflict: ['同一次回答的响应标识不一致', 'Conflicting response IDs'],
  output_conflict: ['输出分片与最终回答不一致', 'Deltas and final answer disagree'],
  unexpected_payload: ['文本检测收到其他类型的内容', 'Unexpected non-text content'],
  unsupported_event: ['收到未支持的流事件', 'Unsupported stream event'],
  empty_output: ['上游已结束，未返回可见答案', 'Stream ended with no visible answer'],
  response_too_large: ['响应超出检测读取上限', 'Probe response size limit exceeded'],
  unsafe_output: ['回答未通过内容校验，已隐藏', 'Output withheld by safety checks'],
  timeout: ['请求超时，未确认是否完成', 'Timed out before completion was confirmed'],
  canceled: ['请求被取消，未确认是否完成', 'Canceled before completion was confirmed'],
  transport_error: ['连接中断，未确认是否完成', 'Connection interrupted before confirmation'],
  interrupted: ['检测被中断，未收到最终回执', 'Probe interrupted without a final receipt'],
  incomplete: ['流已中断，缺少可信结束事件', 'Stream ended without a valid terminal event'],
  invalid_configuration: ['请检查账号的连接配置', 'Check the account connection settings'],
  invalid_prompt: ['题目内容无效', 'Invalid question'],
  unsupported_account: ['该账号不支持检测', 'Unsupported account'],
  unsupported_model: ['该账号不支持所选模型', 'Unsupported model']
} as const

export function probeDiagnostic(code: string, locale: string) {
  const zh = locale.startsWith('zh')
  const match = /^upstream_([1-5]\d{2})$/.exec(code)
  if (match) {
    const status = match[1]
    const label = zh ? '上游' : 'Upstream'
    const hint = status === '403'
      ? (zh ? '拒绝访问' : 'Access denied')
      : status === '429' ? (zh ? '请求受限' : 'Rate limited')
        : status === '503' ? (zh ? '服务暂不可用' : 'Service unavailable') : ''
    return { code, text: [label + ' HTTP ' + status, hint].filter(Boolean).join(' · ') }
  }
  if (!Object.prototype.hasOwnProperty.call(reasons, code)) {
    return { code: '', text: zh ? '未能确认检测结果' : 'No confirmed result' }
  }
  return { code, text: reasons[code as keyof typeof reasons][zh ? 0 : 1] }
}
