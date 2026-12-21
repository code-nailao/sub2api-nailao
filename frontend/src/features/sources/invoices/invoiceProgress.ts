import type { Invoice, InvoiceStage } from '@/api/invoices'
import { useInvoiceI18n } from './messages'

const zh = {
  admin: {
    unprocessed: '待处理', processing: '财务处理中', awaiting_delivery: '待交付',
    delivered: '已交付', rejected: '已驳回'
  },
  user: {
    unprocessed: '已提交', processing: '开票中', awaiting_delivery: '待上传',
    delivered: '可下载', rejected: '已驳回'
  }
}

const en: typeof zh = {
  admin: {
    unprocessed: 'Pending', processing: 'With finance', awaiting_delivery: 'Awaiting delivery',
    delivered: 'Delivered', rejected: 'Rejected'
  },
  user: {
    unprocessed: 'Submitted', processing: 'Being issued', awaiting_delivery: 'Awaiting upload',
    delivered: 'Ready to download', rejected: 'Rejected'
  }
}

export function getInvoiceStage(row: Invoice): InvoiceStage {
  if (row.stage === 'delivered' && !row.attachments?.length) return 'awaiting_delivery'
  if (row.stage) return row.stage
  if (row.status === 'rejected') return 'rejected'
  // A reopened invoice retains its original accounting status and may still have old files.
  if (row.status === 'issued' && !row.reworking) {
    return row.attachments?.length ? 'delivered' : 'awaiting_delivery'
  }
  return row.finance_sent_at ? 'processing' : 'unprocessed'
}

// Reuse the component's locale when it already has a local invoice composer.
export function useInvoiceProgress(locale = useInvoiceI18n().locale) {
  function stageLabel(stage: InvoiceStage, admin: boolean): string {
    const labels = locale.value.startsWith('zh') ? zh : en
    return (admin ? labels.admin : labels.user)[stage]
  }
  return { stageLabel }
}
