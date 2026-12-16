import { apiClient } from '@/api/client'

export type StatusGroup = 'global' | 'regional' | 'gateway'
export type StatusState = 'operational' | 'degraded' | 'outage' | 'maintenance' | 'unknown' | 'link'
export interface OfficialPage {
  id: string
  name: string
  url: string
  group: StatusGroup
  platform: string
  state: StatusState
  checked_at?: string
}

export async function officialPages(catalog: boolean, signal: AbortSignal): Promise<{ items: OfficialPage[]; snapshot: boolean }> {
  const { data } = await apiClient.get<{ items: OfficialPage[]; snapshot?: boolean }>('/official-status', {
    params: catalog ? { catalog: 1 } : undefined, signal, timeout: 9500
  })
  // External destinations are supplied only by the site's status directory.
  const items = data.items.filter(item => {
    try {
      const url = new URL(item.url)
      return url.protocol === 'https:' && !url.username && !url.password
    } catch {
      return false
    }
  })
  return { items, snapshot: data.snapshot === true }
}

export function platformPages(pages: OfficialPage[], platforms: ReadonlySet<string>) {
  // Preserve the administrator's order and let each source report independently.
  const seen = new Set<string>()
  return pages.filter(item => {
    if (!item.platform || !platforms.has(item.platform) || seen.has(item.url)) return false
    seen.add(item.url)
    return true
  })
}

export const statusCopy = {
  zh: {
    title: '厂商官方状态', short: '官方状态', hint: '以下为厂商公开信息，本站可用性请查看渠道状态。',
    refresh: '刷新状态', loading: '正在获取官方状态…', failed: '暂时无法刷新状态，请稍后重试。',
    empty: '暂未配置厂商状态页', updated: '最近检查', all: '全部', global: '海外', regional: '国内', gateway: '网关',
    operational: '运行正常', degraded: '性能下降', outage: '服务中断', maintenance: '维护中',
    unknown: '暂未获取', link: '仅公告', open: '打开官方状态页', checked: '已获取', alerts: '异常或维护',
    sampled: '本地快照',
  },
  en: {
    title: 'Official provider status', short: 'Official status', hint: 'Provider reports are independent of channel availability on this site.',
    refresh: 'Refresh status', loading: 'Checking providers…', failed: 'Status refresh failed. Please try again.',
    empty: 'No provider pages configured', updated: 'Last checked', all: 'All', global: 'Global', regional: 'China', gateway: 'Gateways',
    operational: 'Operational', degraded: 'Degraded', outage: 'Outage', maintenance: 'Maintenance',
    unknown: 'Unavailable', link: 'Notices only', open: 'Open official status page', checked: 'Reporting', alerts: 'Issues or maintenance',
    sampled: 'Local snapshot',
  }
}
