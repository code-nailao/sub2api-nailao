import type { Usage } from './api'

function csvField(input: string | number) {
  const raw = String(input)
  const safe = /^[\s\u200B-\u200D\uFEFF]*[=+@\-]/u.test(raw) ? "'" + raw : raw
  return '"' + safe.replace(/"/g, '""') + '"'
}

export function usageCsv(items: Usage[]) {
  const columns = ['created_at','user_id','username','api_key_id','model','input_tokens','output_tokens','actual_cost'] as const
  return [columns.join(','), ...items.map(row => columns.map(key => csvField(row[key])).join(','))].join('\r\n')
}
