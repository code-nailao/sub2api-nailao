export const DEFAULT_POOL_MODE_RETRY_COUNT = 3
export const MAX_POOL_MODE_RETRY_COUNT = 10
export const DEFAULT_POOL_MODE_RETRY_STATUS_CODES = [401, 403, 429]

export interface PoolMode {
  enabled: boolean
  retryCount: number | ''
  statusCodes: string
}

function normalizeCount(value: number | '') {
  if (value === '' || !Number.isFinite(value)) return DEFAULT_POOL_MODE_RETRY_COUNT
  return Math.max(0, Math.min(MAX_POOL_MODE_RETRY_COUNT, Math.trunc(value)))
}

function normalizeCodes(values: unknown[]) {
  const valid = values.map(Number).filter(value => Number.isInteger(value) && value >= 100 && value <= 599)
  return [...new Set(valid)].sort((a, b) => a - b)
}

export function readPoolMode(credentials?: Record<string, unknown>, kind: 'apikey' | 'bedrock' = 'apikey'): PoolMode {
  const count = credentials?.pool_mode_retry_count
  const codes = credentials?.pool_mode_retry_status_codes
  // Preserve Bedrock's stored numeric draft until submission.
  const retryCount = kind === 'bedrock'
    ? (typeof count === 'number' && count >= 0 ? count : DEFAULT_POOL_MODE_RETRY_COUNT)
    : normalizeCount(Number(count ?? DEFAULT_POOL_MODE_RETRY_COUNT))
  return {
    enabled: credentials?.pool_mode === true,
    retryCount,
    statusCodes: Array.isArray(codes) ? normalizeCodes(codes).join(', ') : ''
  }
}

export function writePoolMode(pool: PoolMode, credentials: Record<string, unknown>, mode: 'create' | 'edit') {
  if (!pool.enabled) {
    if (mode === 'edit') {
      delete credentials.pool_mode
      delete credentials.pool_mode_retry_count
      delete credentials.pool_mode_retry_status_codes
    }
    return
  }
  credentials.pool_mode = true
  credentials.pool_mode_retry_count = normalizeCount(pool.retryCount)
  const codes = normalizeCodes(pool.statusCodes.split(/[,\s]+/))
  if (codes.length) credentials.pool_mode_retry_status_codes = codes
  else if (mode === 'edit') delete credentials.pool_mode_retry_status_codes
}
