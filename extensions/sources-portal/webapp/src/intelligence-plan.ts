import type { AdminMonitorPlan } from './intelligence-types'

export function manualBlocked(plan: AdminMonitorPlan) {
  return plan.key_status !== 'active' || Boolean(plan.limits_need_review || plan.limits_resume_required)
}

function validLimits(plan: AdminMonitorPlan) {
  return Number.isFinite(plan.daily_limit) && plan.daily_limit >= 0 && Number.isFinite(plan.quota) && plan.quota >= 0
}

export function hasLimitState(plan: AdminMonitorPlan) {
  return validLimits(plan) && typeof plan.enabled === 'boolean' && typeof plan.key_status === 'string' && Boolean(plan.key_status.trim()) &&
    Number.isSafeInteger(plan.group_id) && plan.group_id > 0 && Number.isSafeInteger(plan.revision) && plan.revision > 0 &&
    typeof plan.model === 'string' && Boolean(plan.model.trim()) &&
    (plan.limits_need_review === undefined || typeof plan.limits_need_review === 'boolean') &&
    (plan.limits_resume_required === undefined || typeof plan.limits_resume_required === 'boolean')
}

// The server omits false flags. A missing numeric field must never become
// an unlimited quota. Reconciliation itself cannot enable a plan.
export function reconciledLimits(plan: AdminMonitorPlan, before: AdminMonitorPlan) {
  if (!plan || !hasLimitState(plan) || plan.id !== before.id || plan.revision !== before.revision + 1 ||
      plan.model !== before.model || plan.group_id !== before.group_id || plan.key_id !== before.key_id ||
      plan.owner_id !== before.owner_id || plan.enabled || plan.limits_need_review) return false
  if (plan.key_status === 'key_unavailable') {
    return !plan.limits_resume_required && plan.daily_limit === before.daily_limit && plan.quota === before.quota
  }
  return plan.limits_resume_required === true
}

// Use one unit for both inputs. A non-minute cadence must survive a round trip
// without a decimal conversion (e.g. 61 / 60 minutes).
export function planFields(plan?: AdminMonitorPlan) {
  const candy = plan?.candy_interval_seconds ?? 300
  const drawing = plan?.pelican_interval_seconds ?? 1200
  const seconds = Boolean(candy % 60 || drawing % 60)
  // The API also accepts limits with finer precision than the UI's usual step.
  const preciseLimits = Boolean(plan && (plan.daily_limit === 0 ||
    [plan.daily_limit, plan.quota].some(v => Number.isFinite(v) && v !== Number(v.toFixed(2)))))
  return {
    group_id: plan?.group_id ?? 0, model: plan?.model ?? '', name: plan?.name ?? '',
    visibility: plan?.visibility || 'admin', reasoning_effort: plan?.reasoning_effort || 'medium',
    enabled: plan?.enabled ?? false, creative_every_five: Boolean(plan?.creative_every_five),
    seconds, candy_interval: seconds ? candy : candy / 60, pelican_interval: seconds ? drawing : drawing / 60,
    preciseLimits, daily_limit: plan ? plan.daily_limit : 20, quota: plan ? plan.quota : 200,
  }
}
export type PlanFields = ReturnType<typeof planFields>

function writableFields(form: PlanFields) {
  const unit = form.seconds ? 1 : 60
  const intervals = [form.candy_interval, form.pelican_interval].map(Number)
  if (intervals.some(v => !Number.isInteger(v) || (v !== 0 && (v * unit < 60 || v * unit > 86400))) ||
      intervals.every(v => !v)) {
    throw Error('至少启用一项检测。间隔须为 60 至 86400 秒或 1 至 1440 分钟的整数，填 0 可关闭该项。')
  }
  const daily = Number(form.daily_limit), quota = Number(form.quota)
  if (!Number.isFinite(daily) || !Number.isFinite(quota) ||
      [form.daily_limit, form.quota].some(v => v == null || String(v).trim() === '')) {
    throw Error('请检查每日限额和累计总额度。')
  }
  return {
    group_id: Number(form.group_id), name: form.name, visibility: form.visibility,
    reasoning_effort: form.reasoning_effort, enabled: form.enabled, creative_every_five: form.creative_every_five,
    candy_interval_seconds: intervals[0] * unit, pelican_interval_seconds: intervals[1] * unit,
    daily_limit: daily, quota,
  }
}

export function planPayload(form: PlanFields, original?: AdminMonitorPlan) {
  const fields = writableFields(form)
  if (original && !validLimits(original)) throw Error('原限额记录不完整，请重新载入配置核对。')
  // Existing limits can reflect Main's policy. Local actions must preserve
  // those values even when a newly edited pair would not be accepted.
  const { daily_limit: daily, quota } = fields
  if (!original || daily !== original.daily_limit || quota !== original.quota) {
    if (daily <= 0 || quota < 0 || quota > 100000 || (quota > 0 && quota < daily)) {
      throw Error('请检查每日限额和累计总额度。每日限额须大于 0，有限总额度不能低于每日限额。')
    }
  }
  if (!original) return { ...fields, model: form.model, revision: 0, expires_in_days: 30 }
  // PUT compares the complete writable plan against the revision being edited.
  // Unchanged limits are comparison values. Only creation specifies a lifetime.
  const before = { ...original, visibility: original.visibility || 'admin', creative_every_five: Boolean(original.creative_every_five) }
  const changed = (Object.keys(fields) as (keyof typeof fields)[]).filter(key => fields[key] !== before[key])
  const modelOnly = original.model !== form.model && !changed.length
  if (original.limits_resume_required || original.key_status === 'key_unavailable') {
    const resumeOnly = original.limits_resume_required && original.key_status !== 'key_unavailable' &&
      fields.enabled && changed.length === 1 && changed[0] === 'enabled'
    const visibilityOnly = changed.length === 1 && changed[0] === 'visibility'
    if (!modelOnly && !(form.model === original.model && (resumeOnly || visibilityOnly))) {
      throw Error('计划已暂停。请单独保存型号、可见范围或启用状态。')
    }
  }
  return {
    ...fields, model: form.model, previous_model: original.model, revision: original.revision,
    ...(modelOnly ? { model_only: true } : {}),
  }
}
