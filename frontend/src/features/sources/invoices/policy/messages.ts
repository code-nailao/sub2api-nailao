import { useI18n } from 'vue-i18n'

const zh = {
  serviceDraft: '载入服务类开票模板', verifyDraft: '请逐项核对开票主体、票面税率与开票费率。保存后将对新申请生效。',
  add: '添加规则', edit: '编辑规则', copy: '复制规则', remove: '删除规则', actions: '操作',
  seller: '开票主体类型', item: '开票项目', category: '发票类型', normal: '普通发票', special: '专用发票',
  tax: '税率', chooseTax: '请选择税率', zero: '0%（零税率）', exempt: '免税', custom: '自定义',
  fee: '扣费率', noFee: '不收费', zeroFee: '设为 0% 不收费',
  feeHint: '用户勾选确认并提交开票申请时，按本次开票金额 × 扣费率从账户余额扣费，开票金额不变。申请被驳回后，费用全额退回余额。',
  invalidFeeConfig: '开票规则中的扣费率无效，已禁止保存。请核对配置后重新加载。',
  customTax: '自定义税率', enabled: '启用', apply: '确定', cancel: '取消', delete: '删除',
  history: '停用或删除规则不影响已提交的申请和历史发票。',
  empty: '暂无自定义规则', fallback: '未配置规则时，默认开具普通发票，不收费。',
  restore: '保存后将恢复默认普通发票，不收费。', limit: '最多可配置 {max} 条规则。',
  guidance: '请按实际交易选择开票主体并向财务确认税率。复制规则可为同一项目增加费率选项。',
  showTax: '普票仅一档费率时也显示票面税率',
  chooseSeller: '请选择开票主体类型', unknownSeller: '存在无法识别的开票主体类型，已禁止保存。请核对配置后重新加载。',
  itemHint: '开票项目对用户可见。请只填写真实服务名称，不要填写公司名称。',
  invalidItem: '开票项目须为 1 至 60 个字符。',
  invalidRate: '请输入 0 至 100 之间的百分数，最多两位小数。', positive: '专用发票税率必须大于 0%。',
  duplicate: '该主体、项目和发票类型下已有相同的票面税率和扣费率。', needNormal: '请至少启用一条普通发票规则，或清空全部规则。',
  days: '预计开票时间', unit: '个工作日', hideDays: '设为 0 时不显示预计时间。', invalidDays: '请输入 0 至 90 的整数。',
  confirmRemove: '确定删除「{rule}」？保存后生效。',
  save: '保存更改', saving: '保存中…', saved: '开票规则已保存', unsaved: '有未保存的更改',
  loading: '正在加载开票规则…', loadError: '开票规则加载失败', retry: '重试',
  saveError: '未能确认保存结果。草稿已保留，请核对后重试。',
  conflict: '规则已在别处更新。草稿已保留，请记录修改后重新加载。',
  reload: '重新加载', discard: '重新加载成功后会丢弃当前草稿，确定继续？',
  reloadError: '重新加载失败，草稿已保留。请重试。'
}

const en: typeof zh = {
  serviceDraft: 'Load service invoice template', verifyDraft: 'Check the issuer, VAT and fees for each item before saving. New rules apply to future requests.',
  add: 'Add rule', edit: 'Edit rule', copy: 'Copy rule', remove: 'Delete rule', actions: 'Actions',
  seller: 'Issuer type', item: 'Invoice item', category: 'Invoice type', normal: 'Standard', special: 'Special VAT',
  tax: 'Tax rate', chooseTax: 'Select a tax rate', zero: '0% (zero-rated)', exempt: 'Exempt', custom: 'Custom',
  fee: 'Fee rate', noFee: 'No fee', zeroFee: 'Set to 0% for no fee',
  feeHint: 'When users confirm and submit, we deduct the fee (requested amount × fee rate) from their balance. The invoice amount stays the same. We refund the full fee if the request is rejected.',
  invalidFeeConfig: 'Invalid invoice fee rate. Saving is disabled. Check the settings and reload.',
  customTax: 'Custom tax rate', enabled: 'Enabled', apply: 'Apply', cancel: 'Cancel', delete: 'Delete',
  history: 'Disabling or deleting a rule leaves existing requests and invoices unchanged.',
  empty: 'No custom rules', fallback: 'Without rules, standard invoices are issued at no charge.',
  restore: 'Saving will restore standard invoices with no fee.', limit: 'You can configure up to {max} rules.',
  guidance: 'Choose the issuer for the transaction and confirm the tax rate with finance. Copy a rule to offer another rate for the same item.',
  showTax: 'Show VAT even for a single standard invoice rate',
  chooseSeller: 'Select an issuer type', unknownSeller: 'Unrecognized issuer type. Saving is disabled. Check the settings and reload.',
  itemHint: 'Users can see this item. Enter only the name of the service provided. Do not include a company name.',
  invalidItem: 'Enter an item of 1 to 60 characters.',
  invalidRate: 'Enter 0 to 100 with up to two decimal places.', positive: 'Special VAT invoices require a tax rate above 0%.',
  duplicate: 'This issuer, item and invoice type already have the same tax and fee rates.',
  needNormal: 'Enable at least one standard invoice rule or remove all rules.',
  days: 'Estimated processing time', unit: 'business days', hideDays: 'Set to 0 to hide the estimate.',
  invalidDays: 'Enter a whole number from 0 to 90.',
  confirmRemove: 'Delete “{rule}”? This takes effect when you save.',
  save: 'Save changes', saving: 'Saving…', saved: 'Invoice rules saved', unsaved: 'Unsaved changes',
  loading: 'Loading invoice rules…', loadError: 'Could not load invoice rules', retry: 'Retry',
  saveError: 'Save unconfirmed. Your draft is intact. Check the settings and try again.',
  conflict: 'Rules changed elsewhere. Your draft is intact. Note your changes before reloading.',
  reload: 'Reload', discard: 'Reloading will discard your draft once the latest rules load. Continue?',
  reloadError: 'Reload failed. Your draft is intact. Try again.'
}

export function usePolicyI18n() {
  return useI18n({ useScope: 'local', messages: { zh, en } })
}
