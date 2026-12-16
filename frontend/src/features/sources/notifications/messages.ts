const zh = {
  title: '通知',
  unread: '{count} 条未读',
  notifications: '站内消息',
  announcements: '站点公告',
  markAll: '全部标为已读',
  marked: '消息已标为已读',
  allMarked: '站内消息已全部标为已读',
  readError: '标记已读失败，请重试',
  empty: '暂无站内消息',
  more: '加载更多',
  failed: '站内消息加载失败',
  detailError: '暂时无法打开这条消息，请稍后重试',
  retry: '重试',
  ticket_new: '收到新工单',
  ticket_reply: '用户回复了工单',
  ticket_response: '客服回复了你的工单',
  invoice_new: '收到开票申请',
  invoice_ready: '发票已开具，可下载',
  invoice_rejected: '开票申请未通过'
}

const en: Record<keyof typeof zh, string> = {
  title: 'Notifications',
  unread: '{count} unread',
  notifications: 'Messages',
  announcements: 'Site announcements',
  markAll: 'Mark all as read',
  marked: 'Message marked as read',
  allMarked: 'All messages marked as read',
  readError: 'Could not mark as read. Please try again.',
  empty: 'No messages',
  more: 'Load more',
  failed: 'Could not load messages',
  detailError: 'Could not open this message. Please try again.',
  retry: 'Retry',
  ticket_new: 'New support ticket',
  ticket_reply: 'A user replied to a ticket',
  ticket_response: 'Support replied to your ticket',
  invoice_new: 'New invoice request',
  invoice_ready: 'Invoice ready to download',
  invoice_rejected: 'Invoice request rejected'
}

export const messages = { zh, en }
