import { useI18n } from 'vue-i18n'

const zh = {
  title: '模型探针设置', batchTitle: '批量设置模型探针', defaults: '全局默认', all: '应用到全部 OpenAI 账号',
  allScope: '全部 OpenAI 账号', selection: '已勾选 {count} 个账号', split: '自动分为 {count} 批',
  multi: '共 {total} 个账号，确认后分 {count} 批依次处理。中途停止时，已完成的批次保留。',
  reading: '正在预览第 {n} 批', writing: '正在处理第 {n} / {total} 批',
  remaining: '已处理 {done} 个 · 剩余 {count} 个账号', resume: '核对剩余账号',
  partial: '已处理 {done} 个，剩余 {count} 个需重新预览。', partialUnknown: '已处理 {done} 个，另有 {count} 个待核对。本批提交结果未确认。',
  reconciled: '已核对 {count} 个账号', verified: '剩余账号的间隔已符合设置，无需再次提交。',
  completed: '已处理 {count} 个账号（含跳过）。',
  defaultsHint: '仅预填新计划。保存不会创建、启用或修改任何计划。',
  existingHint: '已有计划只改间隔，保留启停状态、模型、题库、隔离、连续计数和历史记录。',
  interval: '检测间隔（3–1440）', minutes: '分钟', range: '请输入 3 至 1440 之间的整数。',
  cadence: '每个账号每次只发一道题，多题库轮换，不增加请求次数。',
  create: '为未配置的账号新建并启用计划', createHint: '下方仅用于合格账号的新计划，不改默认值。',
  intervalOnly: '未配置计划的账号会跳过，无需选择模型或题库。',
  model: '检测模型', chooseModel: '选择或输入文本模型', enterModel: '搜索或输入模型名，按回车确认', useModel: '使用',
  invalidModel: '请输入有效的文本模型名，最多 120 个字符。',
  bank: '题库', bankHint: '已保存的默认题库不能删除，请先换库并保存。',
  noBanks: '暂无题库，请先在题库管理中新建。', missingBank: '请取消不可用的题库，并至少选择一份可用题库。',
  banksFailed: '无法读取题库。', guard: '自动隔离', guardHint: '连续答错 2 次后仅作保底，连续答对 3 次后恢复。请求异常不算答错。',
  on: '开启', off: '关闭', loading: '加载中…', loadFailed: '无法读取全局默认值。', retry: '重试', reload: '重新载入',
  save: '保存默认值', saving: '保存中…', saved: '默认值已保存，未更改计划。', saveFailed: '无法保存默认值，请核对设置。',
  saveConflict: '默认值已在别处更新。重新载入将替换当前草稿。',
  emptySelection: '请先勾选有效账号。',
  preview: '预览变更', previewing: '正在预览…', again: '重新预览', edit: '修改设置', previewTitle: '变更预览',
  previewFailed: '无法获取完整预览，请核对账号和设置后重新预览。', previewExpired: '预览已失效，请重新预览并确认费用。',
  daily: '每日预计请求',
  dailyHint: '仅统计本次新建和改间隔后仍启用的计划。每次一道题，繁忙时排队，不补发。请求量仅为估算，不保证实际吞吐量。',
  details: '账号明细', find: '搜索账号或动作', total: '共 {count} 个账号', matches: '匹配 {count} 个账号，应用范围不变', noMatch: '没有匹配的账号或动作。',
  previous: '上一页', next: '下一页', first: '首页', last: '末页',
  intervalChange: '{from} → {to} 分钟', every: '每 {minutes} 分钟', empty: '没有可预览的账号。', unchanged: '没有需要应用的变更。', account: '账号 #{id}',
  action: { create: '新建并启用', update: '改间隔', skip: '跳过' }, keepOn: '保持开启', keepOff: '保持关闭',
  reason: {
    unsupported: '账号类型不支持', unavailable: '账号不可用', busy: '正在检测', unknown: '上次结果待核对',
    paused: '计划已暂停', no_plan: '未配置计划', unchanged: '间隔未变化', model_unavailable: '模型不可用', other: '不符合条件'
  },
  reviewCost: '核对费用', confirmTitle: '确认批量应用及费用？', confirm: '确认费用并应用', cancel: '取消', close: '关闭',
  cost: '定时检测可能持续产生上游费用。预计每天 {daily} 次请求，仅统计本次变更后启用的计划，不保证实际吞吐量。每个账号每次只发一道题。',
  summary: '新建并启用 {creates} · 改间隔 {updates} · 跳过 {skips}', newOnly: '仅新建计划使用',
  applying: '正在应用…', applied: '已应用预览中的变更。', applyUnknown: '无法确认是否已应用。请先核对计划，不要重复提交。'
}

const en: typeof zh = {
  title: 'Model probe settings', batchTitle: 'Bulk probe settings', defaults: 'Global defaults', all: 'Apply to all OpenAI accounts',
  allScope: 'All OpenAI accounts', selection: 'Selected accounts: {count}', split: 'Split into {count} batches',
  multi: '{total} accounts in {count} sequential batches. Completed batches are kept if interrupted.',
  reading: 'Previewing batch {n}', writing: 'Processing batch {n} of {total}',
  remaining: '{done} processed · {count} remaining', resume: 'Review remaining',
  partial: '{done} processed. Preview the remaining {count} again.', partialUnknown: '{done} processed. Check the remaining {count} before continuing. The last write is unconfirmed.',
  reconciled: '{count} accounts checked', verified: 'The remaining intervals already match. No further submission is needed.',
  completed: '{count} accounts processed, including skipped accounts.',
  defaultsHint: 'Prefill new schedules only. Saving does not create, enable or change any schedule.',
  existingHint: 'Only intervals change. Existing status, model, banks, isolation, streaks and history stay intact.',
  interval: 'Interval (3–1440)', minutes: 'min', range: 'Enter a whole number from 3 to 1440.',
  cadence: 'One question per account per run, even with multiple banks.',
  create: 'Create and enable missing schedules', createHint: 'For eligible accounts only. New schedules do not change your defaults.',
  intervalOnly: 'Accounts without a schedule will be skipped. No model or banks are required.',
  model: 'Test model', chooseModel: 'Select or enter a text model', enterModel: 'Search or type a model name, then press Enter', useModel: 'Use',
  invalidModel: 'Enter a valid text model name of up to 120 characters.',
  bank: 'Question banks', bankHint: 'To delete a default bank, select and save a different bank first.',
  noBanks: 'No banks yet. Create one in Question banks first.', missingBank: 'Deselect unavailable banks and choose at least one available bank.',
  banksFailed: 'Could not load banks.', guard: 'Automatic isolation', guardHint: '2 wrong in a row: fallback only. 3 right in a row: restored. Errors do not count.',
  on: 'On', off: 'Off', loading: 'Loading…', loadFailed: 'Could not load global defaults.', retry: 'Retry', reload: 'Reload',
  save: 'Save defaults', saving: 'Saving…', saved: 'Defaults saved. No schedules changed.', saveFailed: 'Could not save defaults. Check the settings.',
  saveConflict: 'Defaults changed elsewhere. Reloading will replace your draft.',
  emptySelection: 'Select at least one valid account.',
  preview: 'Preview changes', previewing: 'Previewing…', again: 'Preview again', edit: 'Edit settings', previewTitle: 'Preview changes',
  previewFailed: 'Could not load a complete preview. Check the accounts and settings, then preview again.', previewExpired: 'Preview expired. Preview again and confirm costs.',
  daily: 'Est. requests/day',
  dailyHint: 'Changed, active schedules only. One question per run. Busy queues may delay runs; missed runs are not replayed. No throughput guarantee.',
  details: 'Account details', find: 'Name or action', total: '{count} accounts', matches: '{count} found · Scope unchanged', noMatch: 'No matching accounts or actions.',
  previous: 'Previous page', next: 'Next page', first: 'First', last: 'Last',
  intervalChange: '{from} → {to} min', every: 'Every {minutes} min', empty: 'No accounts to preview.', unchanged: 'No changes to apply.', account: 'Account #{id}',
  action: { create: 'Create & enable', update: 'Change interval', skip: 'Skip' }, keepOn: 'Stays enabled', keepOff: 'Stays off',
  reason: {
    unsupported: 'Unsupported account type', unavailable: 'Account unavailable', busy: 'Probe in progress', unknown: 'Result awaiting review',
    paused: 'Schedule paused', no_plan: 'No schedule', unchanged: 'Same interval', model_unavailable: 'Model unavailable', other: 'Not eligible'
  },
  reviewCost: 'Review costs', confirmTitle: 'Confirm changes and costs?', confirm: 'Accept costs and apply', cancel: 'Cancel', close: 'Close',
  cost: 'Scheduled probes may incur recurring upstream charges. Estimated requests per day: {daily}, counting only changed schedules that will be enabled. Throughput is not guaranteed. Each run sends one question per account.',
  summary: 'Create & enable: {creates} · Change interval: {updates} · Skip: {skips}', newOnly: 'New schedules only',
  applying: 'Applying…', applied: 'Previewed changes applied.', applyUnknown: 'The outcome is uncertain. Check the schedules before submitting again.'
}

export function useProbePolicyText() {
  const { t: tr } = useI18n({ useScope: 'local', messages: { zh, en } })
  return { tr }
}
