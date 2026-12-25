import { useI18n } from 'vue-i18n'
import { isStepUpBlocked, stepUpBlockReason } from '@/composables/useStepUp'

const en = {
  title: 'Account automation', policies: 'Policies', schedules: 'Schedules', audit: 'Audit log',
  refresh: 'Refresh', loading: 'Loading…', empty: 'No records match the current filters.', retry: 'Retry',
  readFailed: 'Could not load automation data.', writeFailed: 'Could not save changes.',
  previewFailed: 'Could not preview this schedule.', stale: 'The state changed. Refresh and preview again.',
  invalid: 'Check the values and selected scope.', unavailable: 'Account automation is unavailable.',
  stepUpNeeded: 'Configure two-factor authentication to authorize this change.',
  stepUpKey: 'Authorize this change with an administrator session.',
  savePolicies: 'Save policies', saved: 'Policies saved.', search: 'Search accounts', filter: 'Filter', reset: 'Reset',
  all: 'All', account: 'Account', accountID: 'Account ID', plan: 'Plan', planID: 'Plan ID', actor: 'Administrator', system: 'System',
  auth: 'Auth type', scheduling: 'Scheduling', on: 'Enabled', off: 'Disabled', enabled: 'Enable',
  oauth: 'OAuth', apikey: 'API key', 'setup-token': 'Setup token', upstream: 'Upstream key', bedrock: 'SigV4', service_account: 'Service account',
  templates: 'New account templates', templateHelp: 'Enabled templates set concurrency, priority and load factor when an account of that auth type is created.',
  concurrency: 'Concurrency', priority: 'Priority', loadFactor: 'Load factor',
  promotion: 'Concurrency promotion', promotionHelp: 'New accounts in selected groups gain concurrency after verified successful text responses. Evidence is deduplicated. Team requests are routed, metered and settled through the team wallet. Their successful responses do not count toward promotion.',
  successes: 'Successes per step', step: 'Step size', maximum: 'Maximum concurrency', cooldown: 'Cooldown (min)',
  ranking: 'Within-group ranking', rankingHelp: 'Reorders eligible Responses candidates at the same priority using recent response speed, probe results and the account rate multiplier. Team requests still follow normal routing and billing rules. Their successful responses are excluded from ranking samples.',
  fallback: 'Prefer OAuth with API key fallback', fallbackHelp: 'Uses fresh quota, recent results and available capacity. The original order applies while evidence is missing.',
  window: 'Observation window (min)', samples: 'Minimum samples', effect: 'Effect weight', rate: 'Multiplier weight', quota: 'Minimum remaining quota (%)', load: 'Maximum load (%)',
  admission: 'Probe admission', admissionHelp: 'New OAuth accounts whose groups are all selected start on hold. Run a fee-confirmed model probe from Account Management using the model and banks below.',
  model: 'Probe model', banks: 'Question banks', age: 'Maximum result age (min)', groups: 'Groups', scopeSearch: 'Search options', clear: 'Clear', noneSelected: 'None selected',
  timers: 'Scheduled pauses', timerHelp: 'Enables new pause plans. Previously applied pauses remain eligible for their approved recovery.',
  selectAccount: 'Select an account', pick: 'Select', selected: 'Selected', noAccount: 'Choose an account to preview its schedule.',
  newSchedule: 'Schedule a pause', mode: 'Schedule type', relative: 'After a delay', at: 'At a local time', weekly: 'Weekly window',
  zone: 'IANA time zone', delay: 'Delay (min)', localTime: 'Local date and time', duration: 'Restore after (min)',
  durationHelp: 'Use 0 to keep the pause until a recovery is requested.', weekdays: 'Weekdays', start: 'Window starts', end: 'Window ends',
  mon: 'Mon', tue: 'Tue', wed: 'Wed', thu: 'Thu', fri: 'Fri', sat: 'Sat', sun: 'Sun',
  preview: 'Preview', previewTitle: 'Execution preview', pauseAt: 'Pause at', restoreAt: 'Restore at', utc: 'UTC',
  noRestore: 'Recovery on request', cost: 'New upstream requests', zeroCost: 'None',
  confirmPlan: 'I confirm this account and schedule', create: 'Save plan', planSaved: 'Pause plan saved.',
  planList: 'Automation plans', kind: 'Type', state: 'State', reason: 'Reason', time: 'Time', nextExecution: 'Next execution',
  timer: 'Scheduled pause', action: 'Action', actions: 'Actions', revision: 'Policy revision', versions: 'Concurrency change',
  cancel: 'Cancel plan', restore: 'Request recovery', close: 'Close', confirm: 'Confirm',
  cancelPrompt: 'Cancel this pending pause plan?', restorePrompt: 'Request recovery of the pause owned by this plan?',
  planCanceled: 'Plan canceled.', restoreQueued: 'Recovery requested. See the audit log for the result.',
  scheduled: 'Scheduled', pausing: 'Pausing', paused: 'Paused', restoring: 'Restoring', awaiting_probe: 'Awaiting probe',
  completed: 'Completed', skipped: 'Skipped', canceled: 'Canceled', review: 'Needs review',
  disabled: 'Enable scheduled pauses in Policies first.', plan_exists: 'An active automation plan already exists.',
  account_unavailable: 'The account is currently unavailable for scheduling.', last_candidate: 'At least one group would lose its last available candidate.',
  account_changed: 'The account, scheduling state or group membership changed.', policy_changed: 'The approving policy changed.',
  window_elapsed: 'The pause window elapsed before execution.', safety_guard: 'Scheduling ownership or an eligibility check prevented this action.',
  admin_canceled: 'Canceled by an administrator.', waiting_probe: 'Waiting for an authorized probe result.',
  probe_unresolved: 'An in-progress or uncertain probe requires review.', probe_isolated: 'The probe guard still isolates this account.',
  probe_stale: 'The probe no longer matches the account, plan or question bank version.', probe_not_passed: 'The probe did not pass.',
  policy_saved: 'Saved policies', plan_saved: 'Saved plan', plan_canceled: 'Canceled plan', pause_applied: 'Applied pause',
  pause_skipped: 'Skipped pause', restore_requested: 'Requested recovery', restore_applied: 'Restored scheduling',
  restore_skipped: 'Skipped recovery', admission_held: 'Held for probe admission', admission_passed: 'Released admission hold',
  admission_blocked: 'Admission held', promotion_applied: 'Raised concurrency', accountManagement: 'Open Account Management',
} as const

export type AutomationMessage = keyof typeof en

const zh: Record<AutomationMessage, string> = {
  title: '账号自动化', policies: '自动化策略', schedules: '调度计划', audit: '审计记录',
  refresh: '刷新', loading: '加载中…', empty: '没有符合当前筛选的记录。', retry: '重试',
  readFailed: '未能加载自动化数据。', writeFailed: '未能保存修改。',
  previewFailed: '未能预览该计划。', stale: '状态已变更，请刷新后重新预览。',
  invalid: '请检查输入值和选择范围。', unavailable: '账号自动化暂不可用。',
  stepUpNeeded: '请先配置双重验证，再授权此变更。', stepUpKey: '请使用管理员会话授权此变更。',
  savePolicies: '保存策略', saved: '策略已保存。', search: '搜索账号', filter: '筛选', reset: '重置',
  all: '全部', account: '账号', accountID: '账号 ID', plan: '计划', planID: '计划 ID', actor: '管理员', system: '系统',
  auth: '认证类型', scheduling: '调度', on: '已开启', off: '已关闭', enabled: '启用',
  oauth: 'OAuth', apikey: 'API Key', 'setup-token': 'Setup Token', upstream: '上游密钥', bedrock: 'SigV4', service_account: '服务账号',
  templates: '新建账号模板', templateHelp: '按认证类型启用后，新建账号使用这里的并发、优先级和负载因子。',
  concurrency: '并发', priority: '优先级', loadFactor: '负载因子',
  promotion: '并发晋升', promotionHelp: '选定分组里的新账号收到足量已验证的文本成功终态后提升并发。相同请求只记一次。团队请求照常路由、计量并从团队钱包结算，成功响应不计入并发晋升样本。',
  successes: '每步成功次数', step: '每步增量', maximum: '并发上限', cooldown: '冷却时间（分钟）',
  ranking: '组内排序', rankingHelp: '在同一优先级内按近期响应速度、探针结果和账号倍率重排合格的 Responses 候选。团队请求仍按正常规则路由和计费，成功响应不计入排序样本。',
  fallback: '优先 OAuth，API Key 后备', fallbackHelp: '使用新鲜额度、近期结果和可用并发判断。证据缺失时沿用原顺序。',
  window: '观察窗口（分钟）', samples: '最低样本数', effect: '效果权重', rate: '倍率权重', quota: '最低剩余额度（%）', load: '最高负载（%）',
  admission: '探针准入', admissionHelp: '新建 OAuth 账号的分组全部在范围内时先停调。请到账号管理按下方模型和题库显式确认费用并运行模型探针。',
  model: '探针模型', banks: '题库', age: '结果最长有效期（分钟）', groups: '分组', scopeSearch: '搜索选项', clear: '清空', noneSelected: '未选择',
  timers: '定时停调', timerHelp: '允许新建停调计划。已经生效的暂停仍可按原有授权恢复。',
  selectAccount: '选择账号', pick: '选择', selected: '已选择', noAccount: '选择账号后可预览调度计划。',
  newSchedule: '设置停调', mode: '计划类型', relative: '延迟执行', at: '指定时间', weekly: '每周时段',
  zone: 'IANA 时区', delay: '延迟（分钟）', localTime: '本地日期与时间', duration: '多久后恢复（分钟）',
  durationHelp: '填 0 表示等待人工提交恢复请求。', weekdays: '星期', start: '开始时间', end: '结束时间',
  mon: '一', tue: '二', wed: '三', thu: '四', fri: '五', sat: '六', sun: '日',
  preview: '预览', previewTitle: '执行预览', pauseAt: '停调时间', restoreAt: '恢复时间', utc: 'UTC',
  noRestore: '由管理员请求恢复', cost: '新增上游请求', zeroCost: '无',
  confirmPlan: '我确认对该账号保存此计划', create: '保存计划', planSaved: '停调计划已保存。',
  planList: '自动化计划', kind: '类型', state: '状态', reason: '原因', time: '时间', nextExecution: '下次执行',
  timer: '定时停调', action: '动作', actions: '操作', revision: '策略版本', versions: '并发变化',
  cancel: '取消计划', restore: '请求恢复', close: '关闭', confirm: '确认',
  cancelPrompt: '取消这个待执行的停调计划？', restorePrompt: '请求解除由本计划持有的停调？',
  planCanceled: '计划已取消。', restoreQueued: '恢复请求已登记，请在审计记录查看结果。',
  scheduled: '待执行', pausing: '停调中', paused: '已停调', restoring: '恢复中', awaiting_probe: '等待探针',
  completed: '已完成', skipped: '已跳过', canceled: '已取消', review: '待核对',
  disabled: '请先在策略中启用定时停调。', plan_exists: '该账号已有待执行或生效的自动化计划。',
  account_unavailable: '该账号当前不可调度。', last_candidate: '至少一个分组停调后将没有可用候选。',
  account_changed: '账号配置、调度状态或分组已变更。', policy_changed: '授权该动作的策略已变更。',
  window_elapsed: '执行前停调时段已结束。', safety_guard: '调度归属或账号资格校验阻止了本次动作。',
  admin_canceled: '管理员已取消。', waiting_probe: '等待已授权的探针结论。',
  probe_unresolved: '有进行中或结果不明的探针，需要核对。', probe_isolated: '探针策略仍隔离此账号。',
  probe_stale: '探针结果与账号、计划或题库版本不匹配。', probe_not_passed: '探针未通过。',
  policy_saved: '保存策略', plan_saved: '保存计划', plan_canceled: '取消计划', pause_applied: '已执行停调',
  pause_skipped: '跳过停调', restore_requested: '请求恢复', restore_applied: '已恢复调度', restore_skipped: '跳过恢复',
  admission_held: '因探针准入暂停', admission_passed: '已解除准入暂停', admission_blocked: '保留准入暂停', promotion_applied: '已提升并发',
  accountManagement: '打开账号管理',
}

export function useAutomationText() {
  const { locale } = useI18n()
  const label = (key: string): string => {
    const dictionary = locale.value.startsWith('zh') ? zh : en
    return Object.prototype.hasOwnProperty.call(dictionary, key) ? dictionary[key as AutomationMessage] : (key || '—')
  }
  const date = (value: string | null | undefined, timeZone?: string) => value
    ? new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short', timeZone }).format(new Date(value))
    : '—'
  function errorText(value: unknown, fallback: AutomationMessage) {
    if (isStepUpBlocked(value)) return label(stepUpBlockReason(value) === 'STEP_UP_TOTP_NOT_ENABLED' ? 'stepUpNeeded' : 'stepUpKey')
    const error = (value ?? {}) as { reason?: string; code?: string }
    const reason = error.reason || error.code
    if (reason === 'AUTOMATION_STALE') return label('stale')
    if (reason === 'AUTOMATION_INVALID') return label('invalid')
    if (reason === 'AUTOMATION_DISABLED') return label('disabled')
    if (reason === 'AUTOMATION_HOLD') return label('plan_exists')
    if (reason === 'AUTOMATION_UNAVAILABLE') return label('unavailable')
    return label(fallback)
  }
  return { label, date, errorText }
}
