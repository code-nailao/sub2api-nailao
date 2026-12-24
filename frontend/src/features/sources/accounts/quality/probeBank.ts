import type { BankInput, ProbeBank, ProbeQuestion } from './api'

export const maxQuestions = 100
export const fieldLimits = {
  name: 64, category: 64, version: 64, code: 32, title: 120, prompt: 4000, answer: 512
} as const
export const questionFields = ['code', 'title', 'prompt', 'answer'] as const
type Field = keyof typeof fieldLimits
export type FieldIssue = 'required' | 'tooLong' | 'duplicate' | 'invalidText'

export function bankLabel(bank: ProbeBank) {
  return [bank.name, bank.version, bank.category].filter(Boolean).join(' · ')
}

export function emptyQuestion(): ProbeQuestion {
  return { code: '', title: '', prompt: '', answer: '' }
}

export function newBank(): BankInput {
  return { name: '', category: '', version: 'v1', revision: 0, questions: [emptyQuestion()] }
}

// Keep the source snapshot immutable and never include server-owned metadata in a write.
export function bankInput({ name, category, version, revision, questions }: BankInput): BankInput {
  return {
    name: name.trim(), category: category.trim(), version: version.trim(), revision,
    questions: questions.map(trimQuestion)
  }
}

function trimAnswer(value: string) {
  // Match the server: ignore boundary padding, never join digits inside an answer.
  return value.replace(/^[\s\u200B\u2060]+|[\s\u200B\u2060]+$/gu, '')
}

function trimQuestion({ code, title, prompt, answer }: ProbeQuestion) {
  return { code: code.trim(), title: title.trim(), prompt: prompt.trim(), answer: trimAnswer(answer) }
}

export function fieldIssue(field: Field, value: string): FieldIssue | undefined {
  const text = field === 'answer' ? trimAnswer(value) : value.trim()
  if (!text && field !== 'category') return 'required'
  // Avoid silently changing a pasted multi-line title in a single-line control.
  if (/[^\P{Cc}\t\r\n]|\p{Cs}|\p{Bidi_Control}/u.test(text) ||
    (field !== 'prompt' && field !== 'answer' && /[\r\n]/.test(text))) return 'invalidText'
  const limit = fieldLimits[field]
  if (text.length > limit && (text.length > limit * 2 || [...text].length > limit)) return 'tooLong'
}

export function questionIssues(rows: ProbeQuestion[], existing: ProbeQuestion[] = []) {
  const codes = new Set(existing.map(q => q.code.trim().toLowerCase()))
  return rows.map(row => {
    const issues: Partial<Record<keyof ProbeQuestion, FieldIssue>> = {}
    for (const field of questionFields) {
      const issue = fieldIssue(field, row[field])
      if (issue) issues[field] = issue
    }
    const code = row.code.trim().toLowerCase()
    if (code && codes.has(code)) issues.code = 'duplicate'
    codes.add(code)
    return issues
  })
}

type Preview =
  | { rows: ProbeQuestion[] }
  | { error: 'jsonInvalid' | 'jsonArray' | 'questionLimit' }
  | { error: 'jsonShape'; row: number }
  | { error: 'jsonField'; row: number; field: keyof ProbeQuestion; issue: FieldIssue }

function isQuestion(item: unknown): item is ProbeQuestion {
  if (!item || typeof item !== 'object' || Array.isArray(item)) return false
  return Object.keys(item).length === questionFields.length &&
    questionFields.every(field => typeof (item as Record<string, unknown>)[field] === 'string')
}

export function previewQuestions(source: string, existing: ProbeQuestion[]): Preview {
  let items: unknown
  try {
    items = JSON.parse(source)
  } catch {
    return { error: 'jsonInvalid' }
  }
  if (!Array.isArray(items) || !items.length) return { error: 'jsonArray' }
  if (existing.length + items.length > maxQuestions) return { error: 'questionLimit' }
  const rows: ProbeQuestion[] = []
  for (const item of items) {
    if (!isQuestion(item)) return { error: 'jsonShape', row: rows.length + 1 }
    rows.push(trimQuestion(item))
  }
  const issues = questionIssues(rows, existing)
  for (const [index, errors] of issues.entries()) {
    for (const field of questionFields) {
      const issue = errors[field]
      if (issue) return { error: 'jsonField', row: index + 1, field, issue }
    }
  }
  return { rows }
}
