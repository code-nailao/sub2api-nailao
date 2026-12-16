import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import type { TempUnschedulableRule, TempUnschedulableScope } from '@/types'

export interface TempUnschedRuleForm {
  error_code: number | null
  keywords: string
  duration_minutes: number | null
  description: string
  // 作用范围：account 暂停整个账号，model 只冷却本次请求的模型。
  scope: TempUnschedulableScope
}

function formatTempUnschedKeywords(value: unknown) {
  if (Array.isArray(value)) {
    return value
      .filter((item): item is string => typeof item === 'string')
      .map((item) => item.trim())
      .filter((item) => item.length > 0)
      .join(', ')
  }
  if (typeof value === 'string') {
    return value
  }
  return ''
}

// 未设置 scope 的规则由后端按「401 账号级、其余模型级」处理，这里按同一规则回显，
// 保证打开再保存不改变规则行为。
function resolveTempUnschedScope(value: unknown, errorCode: number | null): TempUnschedulableScope {
  const scope = typeof value === 'string' ? value.trim().toLowerCase() : ''
  if (scope === 'account' || scope === 'model') {
    return scope
  }
  return errorCode === 401 ? 'account' : 'model'
}

const splitTempUnschedKeywords = (value: string) => {
  return value
    .split(/[,;]/)
    .map((item) => item.trim())
    .filter((item) => item.length > 0)
}

function toPositiveNumber(value: unknown) {
  const num = Number(value)
  if (!Number.isFinite(num) || num <= 0) {
    return null
  }
  return Math.trunc(num)
}

export const buildTempUnschedRules = (rules: TempUnschedRuleForm[]) => {
  const out: TempUnschedulableRule[] = []

  for (const rule of rules) {
    const errorCode = Number(rule.error_code)
    const duration = Number(rule.duration_minutes)
    const keywords = splitTempUnschedKeywords(rule.keywords)
    if (!Number.isFinite(errorCode) || errorCode < 100 || errorCode > 599) {
      continue
    }
    if (!Number.isFinite(duration) || duration <= 0) {
      continue
    }
    if (keywords.length === 0) {
      continue
    }
    out.push({
      error_code: Math.trunc(errorCode),
      keywords,
      duration_minutes: Math.trunc(duration),
      description: rule.description.trim(),
      scope: rule.scope
    })
  }

  return out
}

export function useTempUnschedRules() {
  const { t } = useI18n()
  const appStore = useAppStore()
  const tempUnschedEnabled = ref(false)
  const tempUnschedRules = ref<TempUnschedRuleForm[]>([])

  function loadTempUnschedRules(credentials?: Record<string, unknown>) {
    tempUnschedEnabled.value = credentials?.temp_unschedulable_enabled === true
    const rawRules = credentials?.temp_unschedulable_rules
    if (!Array.isArray(rawRules)) {
      tempUnschedRules.value = []
      return
    }

    tempUnschedRules.value = rawRules.map((rule) => {
      const entry = rule as Record<string, unknown>
      const errorCode = toPositiveNumber(entry.error_code)
      return {
        error_code: errorCode,
        keywords: formatTempUnschedKeywords(entry.keywords),
        duration_minutes: toPositiveNumber(entry.duration_minutes),
        description: typeof entry.description === 'string' ? entry.description : '',
        scope: resolveTempUnschedScope(entry.scope, errorCode)
      }
    })
  }

  const applyTempUnschedConfig = (credentials: Record<string, unknown>) => {
    if (!tempUnschedEnabled.value) {
      delete credentials.temp_unschedulable_enabled
      delete credentials.temp_unschedulable_rules
      return true
    }

    const rules = buildTempUnschedRules(tempUnschedRules.value)
    if (rules.length === 0) {
      appStore.showError(t('admin.accounts.tempUnschedulable.rulesInvalid'))
      return false
    }

    credentials.temp_unschedulable_enabled = true
    credentials.temp_unschedulable_rules = rules
    return true
  }

  return { tempUnschedEnabled, tempUnschedRules, loadTempUnschedRules, applyTempUnschedConfig }
}
