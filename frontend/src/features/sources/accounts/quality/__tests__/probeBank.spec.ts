import { describe, expect, it } from 'vitest'
import { bankInput, fieldIssue, fieldLimits, previewQuestions, questionIssues } from '../probeBank'
import type { ProbeBank, ProbeQuestion } from '../api'

const example = { code: 'Q1', title: 'Sum', prompt: '2 + 3 = ?', answer: '5' }
const another = { ...example, code: 'Q2' }
const paste = (items: unknown, existing: ProbeQuestion[] = []) => previewQuestions(JSON.stringify(items), existing)

describe('probe bank validation', () => {
  it('counts trimmed code points, not UTF-16 units; only category is optional', () => {
    for (const field of Object.keys(fieldLimits) as (keyof typeof fieldLimits)[]) {
      const max = fieldLimits[field]
      expect(fieldIssue(field, '  ' + '🙂'.repeat(max) + '  ')).toBeUndefined()
      expect(fieldIssue(field, '🙂'.repeat(max + 1))).toBe('tooLong')
      expect(fieldIssue(field, '\t ')).toBe(field === 'category' ? undefined : 'required')
    }
    expect(fieldIssue('prompt', 'first\n\tsecond')).toBeUndefined()
    expect(fieldIssue('answer', 'a\u0000b')).toBe('invalidText')
    expect(fieldIssue('answer', '\uD800')).toBe('invalidText')
    expect(fieldIssue('title', 'a\u202eb')).toBe('invalidText')
  })

  it('keeps revisions and inner whitespace but never includes read-only metadata or shares objects', () => {
    const bank: ProbeBank = { id: 2, updated_at: '', revision: 9, name: ' A ', version: ' v1 ', category: ' ',
      questions: [{ ...example, prompt: '  first\n  second  ', code: ' Q1 ' }] }
    const data = bankInput(bank)
    expect(data).toEqual({ revision: 9, name: 'A', version: 'v1', category: '', questions: [{ ...example, prompt: 'first\n  second' }] })
    data.questions[0].answer = 'other'
    expect(bank.questions[0].answer).toBe('5')
  })

  it('rejects malformed and oversize batches atomically and identifies the pasted row', () => {
    expect(previewQuestions('[', [])).toEqual({ error: 'jsonInvalid' })
    for (const value of [[], false, null, {}]) expect(paste(value)).toEqual({ error: 'jsonArray' })
    for (const invalid of [null, 'abc', {}, { ...another, answer: 5 }, { ...another, extra: 'ignore?' }]) {
      expect(paste([example, invalid])).toEqual({ error: 'jsonShape', row: 2 })
    }
    expect(paste([example, { ...another, prompt: ' ' }])).toEqual({ error: 'jsonField', row: 2, field: 'prompt', issue: 'required' })
    const hundred = Array.from({ length: 100 }, (_, i) => ({ ...example, code: 'code-' + i }))
    expect(paste(hundred)).toEqual({ rows: hundred })
    expect(paste(hundred, [example])).toEqual({ error: 'questionLimit' })
  })

  it('checks uniqueness against both existing drafts and pending rows, ignoring case and surrounding spaces', () => {
    const rows = [example, { ...another, code: ' q1 ' }]
    expect(questionIssues(rows)).toEqual([{}, { code: 'duplicate' }])
    expect(paste(rows)).toEqual({ error: 'jsonField', row: 2, field: 'code', issue: 'duplicate' })
    expect(paste(rows.slice(1), [example])).toEqual({ error: 'jsonField', row: 1, field: 'code', issue: 'duplicate' })
    expect(paste([{ ...another, answer: ' 5 ' }], [example])).toEqual({ rows: [another] })
  })
})
