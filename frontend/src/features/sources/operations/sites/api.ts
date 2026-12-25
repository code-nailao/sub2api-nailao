import { apiClient } from '@/api/client'
import type { WalletOverviewMember } from '@/features/sources/balances/overview'
import { normalizeWalletURL } from '@/features/sources/balances/presentation'

const endpoint = '/admin/upstream-monitor'

export type SiteState = 'active' | 'archived' | 'discovered' | 'unassigned'
export type SiteRisk = 'attention' | 'unverified' | 'clear' | 'empty'
export type RatesWindow = 0 | 1 | 6 | 24 | 72

export interface SiteFields {
  name: string
  origin: string
  category: string
  notes: string
}

export interface SiteRecord extends SiteFields {
  id: number
  state: 'active' | 'archived'
  revision: number
  updated_at: string
}

export interface SiteRate {
  per_hour: number
  unit: string
  window: string
  wallet_count: number
}

export interface SiteSummary extends SiteFields {
  id?: number
  key: string
  state: SiteState
  revision?: number
  updated_at?: string
  risk: SiteRisk
  wallet_count: number
  unknown_wallets: number
  attention_wallets: number
  channel_count: number
  unavailable_channels: number
  unverified_channels: number
  rates: SiteRate[]
}

export interface SiteBalance {
  remaining?: string
  unit?: string
  checked_at?: string
  status: 'ready' | 'low' | 'stale' | 'error' | 'pending' | 'rebind_required' | 'unit_unconfirmed'
  source: 'automatic' | 'portal' | 'none'
}

export interface SiteWallet {
  id: string
  name: string
  query_origin?: string
  explicit: boolean
  members: WalletOverviewMember[]
  balance?: SiteBalance
  rate?: SiteRate
  hours_remaining?: number
  below_threshold: boolean
  history_available: boolean
}

export interface SiteChannel extends WalletOverviewMember {
  explicit: boolean
  wallet_id?: string
  wallet_name?: string
  candidate: boolean
  wallet_supported: boolean
  reference_balance?: SiteBalance
  history_available: boolean
}

export interface SitePage<T> {
  items: T[]
  total: number
  page_size: number
  page: number
}

export interface SiteList extends SitePage<SiteSummary> {
  categories: string[]
  generated_at: string
}

export interface SiteDetails {
  site: SiteSummary
  wallets: SitePage<SiteWallet>
  channels: SitePage<SiteChannel>
  generated_at: string
}

export interface SiteSample {
  checked_at: string
  remaining: string
  unit: string
}

export type AssetKind = 'wallet' | 'account'

export interface AssetValue {
  kind: AssetKind
  key: string
}

export interface SiteAsset extends AssetValue {
  name?: string
  site_id?: number
  available: boolean
}

export interface SiteNotice {
  id: number
  title: string
  body: string
  revision: number
  updated_at: string
}

export type SiteActivityAction = 'site_created' | 'site_updated' | 'site_archived' | 'site_restored' |
  'asset_linked' | 'asset_unlinked' | 'site_imported' | 'notice_added' | 'notice_updated' | 'notice_deleted'

export interface SiteActivity {
  id: number
  action: SiteActivityAction
  occurred_at: string
}

export interface SiteImportResult {
  index: number
  origin?: string
  status: 'ready' | 'existing' | 'invalid_site' | 'duplicate_origin' | 'invalid_asset' |
    'asset_owned' | 'duplicate_asset' | 'asset_missing' | 'created'
  site_id?: number
}

interface PageQuery { page: number; page_size: number }

interface FilterQuery extends PageQuery {
  q: string
  category: string
  state: SiteState | ''
  risk: SiteRisk | ''
  rate_hours: RatesWindow
}

async function read<T>(path: string, params: Record<string, unknown>, signal: AbortSignal): Promise<T> {
  return (await apiClient.get<T>(endpoint + path, { params, signal, timeout: 25000 })).data
}

export const sitesAPI = {
  list(params: FilterQuery, signal: AbortSignal) {
    return read<SiteList>('', { ...params }, signal)
  },
  detail(key: string, walletPage: number, channelPage: number, size: number, rate: RatesWindow, signal: AbortSignal) {
    return read<SiteDetails>('/site', { key, wallet_page: walletPage, channel_page: channelPage, page_size: size, rate_hours: rate }, signal)
  },
  history(siteKey: string, asset: AssetValue, params: PageQuery, signal: AbortSignal) {
    return read<SitePage<SiteSample>>('/history', { site_key: siteKey, ...asset, ...params }, signal)
  },
  assets(kind: AssetKind, query: string, params: PageQuery, signal: AbortSignal, assignedSiteID?: number) {
    return read<SitePage<SiteAsset>>('/assets', { kind, q: query, ...params, assigned_site_id: assignedSiteID }, signal)
  },
  notices(siteID: number, params: PageQuery, signal: AbortSignal) {
    return read<SitePage<SiteNotice>>(`/sites/${siteID}/notices`, { ...params }, signal)
  },
  activity(siteID: number, params: PageQuery, signal: AbortSignal) {
    return read<SitePage<SiteActivity>>(`/sites/${siteID}/activity`, { ...params }, signal)
  },
  async create(fields: SiteFields): Promise<SiteRecord> {
    return (await apiClient.post<SiteRecord>(endpoint + '/sites', fields)).data
  },
  async update(id: number, fields: SiteFields, state: SiteRecord['state'], revision: number): Promise<SiteRecord> {
    return (await apiClient.put<SiteRecord>(`${endpoint}/sites/${id}`, { ...fields, state, revision })).data
  },
  async link(siteID: number, asset: AssetValue, linked: boolean, revision: number): Promise<SiteRecord> {
    const { kind, key } = asset
    return (await apiClient.put<SiteRecord>(`${endpoint}/sites/${siteID}/links`, { kind, key, linked, revision })).data
  },
  async saveNotice(siteID: number, fields: Pick<SiteNotice, 'title' | 'body'>, current?: SiteNotice): Promise<SiteNotice> {
    const path = `${endpoint}/sites/${siteID}/notices`
    const result = current
      ? await apiClient.put<SiteNotice>(`${path}/${current.id}`, { ...fields, revision: current.revision })
      : await apiClient.post<SiteNotice>(path, fields)
    return result.data
  },
  async deleteNotice(siteID: number, notice: SiteNotice): Promise<{ deleted: boolean }> {
    return (await apiClient.delete<{ deleted: boolean }>(`${endpoint}/sites/${siteID}/notices/${notice.id}`, {
      data: { revision: notice.revision }
    })).data
  },
  async previewImport(input: unknown, signal: AbortSignal): Promise<SiteImportResult[]> {
    return (await apiClient.post<SiteImportResult[]>(endpoint + '/import/preview', input, { signal })).data
  },
  async applyImport(input: { sites: unknown[] }, expected: SiteImportResult[]): Promise<SiteImportResult[]> {
    return (await apiClient.post<SiteImportResult[]>(endpoint + '/import/apply', { ...input, expected })).data
  }
}

/** Accept the exact normalized origin from the server, with no destination path. */
export function safeSiteHome(origin: string): string | undefined {
  try {
    const url = new URL(origin)
    if (url.origin !== origin || url.pathname !== '/' || url.username || url.password ||
        url.search || url.hash || normalizeWalletURL(origin) !== origin) return
    const host = url.hostname
    if (!host.includes('.') && !host.startsWith('[') || /(?:^|\.)(?:localhost|internal|local|home)$/.test(host)) return
    if ((host.startsWith('[') || /^\d+\.\d+\.\d+\.\d+$/.test(host)) && !normalizeWalletURL(`http://${url.host}`)) return
    return url.href
  } catch {
    return
  }
}
