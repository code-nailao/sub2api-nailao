import { describe, it, expect } from 'vitest'
import { probeDiagnostic } from '../probeDiagnostics'
import { bankInput, fieldIssue, newBank } from '../probeBank'

describe('probe diagnostics', () => {
  it('shows only local explanations and allowlisted errors', () => {
    expect(probeDiagnostic('not_sent', 'zh-CN').text).toContain('请求未发出')
    expect(probeDiagnostic('not_sent', 'en').text).toContain('Request not sent')
    expect(probeDiagnostic('transport_error', 'zh-CN').text).toContain('未确认')
    expect(probeDiagnostic('upstream_503', 'zh').text).toContain('503 · 服务暂不可用')
    expect(probeDiagnostic('upstream_403', 'en').text).toContain('403 · Access denied')
    expect(probeDiagnostic('response_id_conflict', 'zh-CN').text).toContain('标识')
    expect(probeDiagnostic('response_failed', 'en').code).toBe('response_failed')
    for (const code of ['upstream_500: detail', '__proto__', 'constructor', '<payload>']) {
      const message = probeDiagnostic(code, 'zh')
      expect(message.code).toBe('')
      expect(message.text).not.toContain(code)
    }
  })

  it('strips only harmless answer boundaries and rejects padding-only answers', () => {
    const b = newBank()
    b.questions[0].answer = '\u200b 4\u200b2 \u2060'
    expect(bankInput(b).questions[0].answer).toBe('4\u200b2')
    expect(fieldIssue('answer', '\u200b\ufeff\u2060')).toBe('required')
    expect(fieldIssue('answer', '4\u202e2')).toBe('invalidText')
  })
})
