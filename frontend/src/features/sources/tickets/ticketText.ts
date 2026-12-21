import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { TicketCategory, TicketQuota, TicketStatus } from '@/api/tickets'

const zh = {
  mine: '我的工单', inbox: '工单管理', create: '新建工单', submit: '提交工单', cancel: '取消',
  paused: '暂时无法新建工单，仍可查看和回复已有工单。', disabled: '工单服务已关闭',
  views: '工单视图', search: '搜索工单', reset: '清除筛选', refresh: '刷新', retry: '重试',
  inboxSearch: '搜索工单、用户名、邮箱或用户 ID',
  readPage: '本页标为已读', readFailed: '部分工单未能标为已读', unread: '未读',
  allCategories: '全部分类', allStatuses: '全部状态', loading: '加载中…',
  userViews: { all: '全部', unread: '未读', open: '未关闭', closed: '已关闭' },
  scopes: { all: '全部', unassigned: '未分配', mine: '分配给我' },
  categories: { api: '接口与模型', billing: '充值与账单', account: '账号与权限', other: '其他问题' },
  statuses: { open: '待处理', active: '处理中', waiting: '待我回复', resolved: '已解决', closed: '已关闭' },
  waiting: '等待用户', id: '编号', subject: '工单主题', category: '分类', status: '状态',
  owner: '负责人', updated: '最后更新', created: '创建时间', requester: '提交人',
  manageUser: '用户管理', openUser: '在新标签页中查看此用户', noUsername: '未设置用户名',
  registrationEmail: '注册邮箱', copyEmail: '复制邮箱', copiedEmail: '邮箱已复制',
  recharged: '累计充值', spent: '累计实际消费', spendRange: '包含今天及所有可查历史的实际消费。',
  profileError: '用户资料加载失败', spendError: '累计实际消费加载失败', accountUnavailable: '未找到用户',
  empty: '暂无工单', noMatch: '没有符合条件的工单', loadFailed: '工单加载失败',
  invalid: '工单编号无效', savingFailed: '提交失败，请核对工单后重试', readError: '未能标为已读',
  choose: '请选择问题分类', title: '主题', problemCategory: '问题分类', description: '问题描述',
  today: '今日新建', unlimited: '不限', refreshQuota: '刷新额度', quotaReset: '每天北京时间 0 点重置',
  limitHint: '已达上限，可回复已有工单', limitReached: '今日新建工单已达上限，可回复已有工单。', quotaUnavailable: '暂时无法获取额度',
  titleHint: '用一句话概括问题，至少 3 个字', bodyHint: '请描述操作步骤、实际现象和预期结果，至少 8 个字',
  apiHint: '请描述调用方式、报错信息和预期结果，至少 8 个字',
  billingHint: '请说明遇到问题的操作和订单状态，至少 8 个字',
  optional: '选填', serviceStatus: '本站渠道状态', statusHint: '遇到超时或 5xx 错误？可先查看服务状态。',
  fields: {
    contact: '联系方式', occurred_at: '发生时间', model: '模型', request_id: '请求 ID', error_code: '错误码', order_no: '订单号'
  },
  beijing: '北京时间', contactHint: 'QQ 号、Telegram、手机号或邮箱', orderHint: '可在「我的订单」中查看',
  privacy: '请勿填写密码、密钥等敏感信息，上传前请遮挡截图中的敏感内容。', createdOk: '工单已创建',
  sending: '提交中…', retrySubmit: '重试提交', retryReply: '重试发送',
  uploadFailed: '提交失败，文字和图片已保留，请核对后重试。',
  imageInvalid: '图片无效，请更换为 PNG、JPEG、WebP 或 GIF 图片。',
  imageLimit: '最多上传 4 张图片，每张不超过 5 MiB。请移除超限图片后重试。',
  storageUnavailable: '图片服务暂不可用，请稍后重试，或移除图片后提交。',
  conflict: '本次内容与之前的提交不一致，请先核对工单记录。',
  properties: '工单属性', close: '关闭工单', reopen: '重新打开', closed: '工单已关闭，重新打开后可继续对话',
  assign: '分配给我', unassign: '取消分配', me: '我', user: '用户', staff: '技术支持',
  conversation: '工单对话', public: '公开对话', notes: '内部备注', private: '仅管理员可见',
  expand: '展开全文', collapse: '收起全文',
  noNotes: '暂无内部备注', noMessages: '暂无公开消息', noteHint: '记录处理进展，仅管理员可见',
  replyHint: '补充问题或回复技术支持，请填写文字', publicHint: '填写回复内容，提交人可见',
  reply: '发送回复', replyPublic: '公开回复', saveNote: '保存备注', after: '回复后',
  afterStatuses: { waiting: '等待用户', active: '继续处理', resolved: '标为已解决' },
  sent: '回复已发送', noted: '内部备注已保存', partial: '回复已发送，状态更新失败。请单独修改状态。'
}

const en: typeof zh = {
  mine: 'My tickets', inbox: 'Ticket management', create: 'New ticket', submit: 'Submit ticket', cancel: 'Cancel',
  paused: 'New tickets are paused. You can still view and reply to existing tickets.', disabled: 'Ticket support is disabled',
  views: 'Ticket views', search: 'Search tickets', reset: 'Clear filters', refresh: 'Refresh', retry: 'Retry',
  inboxSearch: 'Search tickets, usernames, emails or user IDs',
  readPage: 'Mark page as read', readFailed: 'Some tickets could not be marked as read', unread: 'Unread',
  allCategories: 'All categories', allStatuses: 'All statuses', loading: 'Loading…',
  userViews: { all: 'All', unread: 'Unread', open: 'Not closed', closed: 'Closed' },
  scopes: { all: 'All', unassigned: 'Unassigned', mine: 'Assigned to me' },
  categories: { api: 'API & models', billing: 'Payments & billing', account: 'Account & access', other: 'Other issues' },
  statuses: { open: 'Open', active: 'In progress', waiting: 'Awaiting my reply', resolved: 'Resolved', closed: 'Closed' },
  waiting: 'Awaiting user', id: 'ID', subject: 'Subject', category: 'Category', status: 'Status',
  owner: 'Assignee', updated: 'Last updated', created: 'Created', requester: 'Requester',
  manageUser: 'Manage user', openUser: 'View this user in a new tab', noUsername: 'No username',
  registrationEmail: 'Account email', copyEmail: 'Copy email', copiedEmail: 'Email copied',
  recharged: 'Total recharged', spent: 'Total spent', spendRange: 'Actual spend today and across all available history.',
  profileError: 'Could not load user', spendError: 'Could not load total spend', accountUnavailable: 'User not found',
  empty: 'No tickets yet', noMatch: 'No matching tickets', loadFailed: 'Could not load tickets',
  invalid: 'Invalid ticket ID', savingFailed: 'Could not submit. Check the ticket before trying again.', readError: 'Could not mark as read',
  choose: 'Select a category', title: 'Subject', problemCategory: 'Issue category', description: 'Description',
  today: 'Created today', unlimited: 'Unlimited', refreshQuota: 'Refresh quota', quotaReset: 'Resets at midnight Beijing time',
  limitHint: 'Limit reached. Replies are still available.',
  limitReached: 'Daily limit reached. You can still reply to existing tickets.', quotaUnavailable: 'Quota unavailable',
  titleHint: 'Brief summary (3+ characters)', bodyHint: 'Describe the steps, what happened and what you expected (at least 8 characters).',
  apiHint: 'Describe your API call, the error and what you expected (at least 8 characters).',
  billingHint: 'Describe what you tried and the current order status (at least 8 characters).',
  optional: 'Optional', serviceStatus: 'Channel status', statusHint: 'Timeout or 5xx error? Check service status first.',
  fields: {
    contact: 'Contact', occurred_at: 'Occurred at', model: 'Model', request_id: 'Request ID', error_code: 'Error code', order_no: 'Order number'
  },
  beijing: 'Beijing time', contactHint: 'QQ ID, Telegram, phone or email', orderHint: 'Find it in My orders',
  privacy: 'Leave out passwords, keys and other sensitive data. Hide these details in screenshots too.', createdOk: 'Ticket created',
  sending: 'Sending…', retrySubmit: 'Retry submission', retryReply: 'Retry reply',
  uploadFailed: 'Submission failed. Your text and images are still here. Check the ticket before retrying.',
  imageInvalid: 'Invalid image. Choose a PNG, JPEG, WebP or GIF image.',
  imageLimit: 'Use up to 4 images of 5 MiB each. Remove any excess images and try again.',
  storageUnavailable: 'Image uploads are unavailable. Try again later or remove the images to continue.',
  conflict: 'This differs from an earlier submission. Check your ticket history before continuing.',
  properties: 'Ticket details', close: 'Close ticket', reopen: 'Reopen', closed: 'Reopen this ticket to continue the conversation.',
  assign: 'Assign to me', unassign: 'Unassign', me: 'Me', user: 'User', staff: 'Support',
  conversation: 'Conversation', public: 'Public replies', notes: 'Internal notes', private: 'Staff only',
  expand: 'Show full message', collapse: 'Show less',
  noNotes: 'No internal notes yet', noMessages: 'No public messages yet', noteHint: 'Leave a note for staff only',
  replyHint: 'Add details or reply to support. Text is required.', publicHint: 'Write a reply visible to the requester',
  reply: 'Send reply', replyPublic: 'Reply publicly', saveNote: 'Save note', after: 'After reply',
  afterStatuses: { waiting: 'Awaiting user', active: 'In progress', resolved: 'Resolve' },
  sent: 'Reply sent', noted: 'Internal note saved', partial: 'Reply sent. The status update failed. Change the status separately.'
}

export function useTicketText() {
  const { locale } = useI18n()
  const text = computed(() => locale.value.startsWith('zh') ? zh : en)
  const categoryOptions = computed(() => Object.entries(text.value.categories).map(([value, label]) => ({ value, label })))
  function categoryLabel(category: TicketCategory) {
    const current = category === 'usage' ? 'billing' : category === 'feedback' ? 'other' : category
    return text.value.categories[current]
  }
  function quotaLabel(quota: TicketQuota) {
    return `${text.value.today} ${quota.used} / ${quota.limit === 0 ? text.value.unlimited : quota.limit}`
  }
  function statusLabel(status: TicketStatus, admin: boolean) {
    return admin && status === 'waiting' ? text.value.waiting : text.value.statuses[status]
  }
  function uploadError(error: unknown) {
    const failure = error as { status?: number; reason?: string } | null
    if (failure?.reason === 'TICKET_IMAGE_INVALID') return text.value.imageInvalid
    if (failure?.reason === 'TICKET_IMAGE_LIMIT' || failure?.status === 413) return text.value.imageLimit
    if (failure?.reason === 'TICKET_STORAGE_UNAVAILABLE') return text.value.storageUnavailable
    if (failure?.reason === 'TICKET_SUBMISSION_CONFLICT') return text.value.conflict
    return text.value.uploadFailed
  }
  return { text, locale, statusLabel, categoryOptions, categoryLabel, quotaLabel, uploadError }
}
