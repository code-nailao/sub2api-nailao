import { useI18n } from 'vue-i18n'

const zh = {
  orders: '可开票订单', records: '开票记录', headers: '发票抬头', admin: '发票管理', credit: '历史入账补录',
  help: '开票说明', eligibility: '哪些订单可以开票？', combine: '如何合并开票？', progress: '如何查看进度？',
  eligibilityText: '人民币充值按实收金额开票，U 充值和管理员加款按当时到账金额减去赠送计算。赠送额度不参与开票，退款中、已退款或已申请的订单不可重复申请。',
  combineText: '同币种订单每次最多可合并 100 笔。全选仅作用于当前页，搜索和翻页会保留已选订单。',
  progressText: '在开票记录中查看处理进度、发票号码或驳回原因。申请被驳回后，可修改资料并重新选择可开票订单。',
  hint: '按实收金额开票，赠送额度不计入。', all: '全部订单', eligible: '仅可开票', available: '可开票',
  orderSearch: '搜索订单号', recordSearch: '搜索申请单号、抬头或订单号', refresh: '刷新', retry: '重试',
  loadError: '加载失败，请重试', saveError: '操作未完成，请刷新后核对状态', noOrders: '暂无符合条件的订单',
  selectAll: '全选本页同币种可开票订单', selected: '已选 {count} 笔', clear: '清空', total: '合计',
  apply: '申请开票', orderNo: '订单号 / 时间', paid: '开票本金', bonus: '赠送额度', amount: '开票金额',
  status: '状态', pending: '待处理', issued: '已开具', rejected: '已驳回', occupied: '已申请',
  refund: '涉及退款', unpaid: '未支付', currency: '暂不支持该币种', unavailable: '不可开票', mismatch: '币种不同',
  preview: '开票预览', summary: '订单明细', submit: '确认提交', submitted: '开票申请已提交',
  previewHint: '所选订单将合并开具一张电子普通发票。', email: '接收邮箱', note: '备注', optional: '选填',
  create: '新建抬头', edit: '编辑', editHeader: '编辑抬头', remove: '删除', removeHeader: '删除抬头',
  confirmRemove: '确定删除“{name}”？已提交的申请不受影响。', removed: '抬头已删除', saved: '抬头已保存',
  prefer: '设为默认', default: '默认', defaultHeader: '设为默认抬头', save: '保存抬头', cancel: '取消', back: '返回',
  noHeaders: '请先新建发票抬头', missing: '未找到该抬头', reuse: '保存常用抬头，申请时可直接选用。',
  kind: '抬头类型', company: '企业', person: '个人', name: '抬头名称', companyName: '企业全称', personName: '个人姓名',
  tax: '纳税人识别号', contact: '常用邮箱', extra: '更多企业资料', address: '注册地址', phone: '联系电话',
  bank: '开户银行', account: '银行账号', invalidName: '抬头须为 2 至 80 个字符，包含文字或数字',
  invalidTax: '税号须为 15 位数字，或 18、20 位字母和数字', invalidEmail: '请填写有效的邮箱地址',
  tooLong: '最多可填写 {count} 个字符', limit: '每次最多可合并 100 笔订单',
  allRecords: '全部记录', noRecords: '暂无开票记录', requestNo: '申请单号 / 时间', actions: '操作',
  details: '详情', detailTitle: '申请详情', process: '处理', created: '申请时间', orderIds: '订单 ID',
  number: '发票号码', reason: '驳回原因', confirmIssued: '确认已开具', reject: '驳回申请', confirmReject: '确认驳回',
  offline: '请在线下开具发票并核对票号后再确认。此操作仅更新申请状态。', updated: '申请状态已更新'
}

const en: typeof zh = {
  orders: 'Orders', records: 'History', headers: 'Billing profiles', admin: 'Invoices', credit: 'Backfill prior credits',
  help: 'Invoice guide', eligibility: 'Which orders qualify?', combine: 'How do I combine orders?', progress: 'Where can I track a request?',
  eligibilityText: 'CNY payments use the amount received. U and manual deposits use the original posted credit less any bonus. Bonus credit, refunds, pending refunds and duplicate requests are excluded.',
  combineText: 'Combine up to 100 orders in one currency. Select all applies to this page. Selections persist across searches and pages.',
  progressText: 'Check History for the status, invoice number or rejection reason. After rejection, correct your details and select eligible orders again.',
  hint: 'Only payments count. Bonus credit is excluded.', all: 'All orders', eligible: 'Eligible only', available: 'Eligible',
  orderSearch: 'Search order number', recordSearch: 'Request, profile or order', refresh: 'Refresh', retry: 'Retry',
  loadError: 'Could not load data', saveError: 'Could not confirm the change. Refresh to check the status.', noOrders: 'No matching orders',
  selectAll: 'Select eligible orders in one currency on this page', selected: '{count} selected', clear: 'Clear', total: 'Total',
  apply: 'Request invoice', orderNo: 'Order / Date', paid: 'Paid', bonus: 'Bonus credit', amount: 'Amount',
  status: 'Status', pending: 'Pending', issued: 'Issued', rejected: 'Rejected', occupied: 'Requested',
  refund: 'Refund', unpaid: 'Unpaid', currency: 'Unsupported currency', unavailable: 'Ineligible', mismatch: 'Currency mismatch',
  preview: 'Invoice preview', summary: 'Orders', submit: 'Submit request', submitted: 'Invoice requested',
  previewHint: 'Selected orders will be combined into one electronic invoice.', email: 'Delivery email', note: 'Note', optional: 'Optional',
  create: 'New profile', edit: 'Edit', editHeader: 'Edit profile', remove: 'Delete', removeHeader: 'Delete profile',
  confirmRemove: 'Delete “{name}”? Existing requests will be preserved.', removed: 'Profile deleted', saved: 'Profile saved',
  prefer: 'Make default', default: 'Default', defaultHeader: 'Set as default profile', save: 'Save profile', cancel: 'Cancel', back: 'Back',
  noHeaders: 'Create a billing profile first', missing: 'Profile not found', reuse: 'Save profiles for future invoice requests.',
  kind: 'Profile type', company: 'Company', person: 'Individual', name: 'Bill to', companyName: 'Company name', personName: 'Full name',
  tax: 'Tax ID', contact: 'Default email', extra: 'Company details', address: 'Registered address', phone: 'Phone',
  bank: 'Bank', account: 'Bank account', invalidName: 'Enter 2–80 characters including a letter or digit',
  invalidTax: 'Enter 15 digits or 18 or 20 letters and digits', invalidEmail: 'Enter a valid email address',
  tooLong: 'Maximum {count} characters', limit: 'Select up to 100 orders per invoice',
  allRecords: 'All records', noRecords: 'No invoices', requestNo: 'Request / Date', actions: 'Actions',
  details: 'Details', detailTitle: 'Request details', process: 'Review', created: 'Requested', orderIds: 'Order IDs',
  number: 'Invoice number', reason: 'Rejection reason', confirmIssued: 'Confirm issued', reject: 'Reject', confirmReject: 'Confirm rejection',
  offline: 'Issue the invoice offline and verify its number before confirming. This action only updates the request status.', updated: 'Request updated'
}

export function useInvoiceI18n() {
  return useI18n({ useScope: 'local', messages: { zh, en } })
}
