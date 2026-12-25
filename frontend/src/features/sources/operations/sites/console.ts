import { computed, onScopeDispose, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { isStepUpBlocked, isStepUpCancelled, stepUpBlockReason, type StepUpController } from '@/composables/useStepUp'
import type { SitePage, SiteRate } from './api'

const en = {
  heading: 'Upstream sites',
  addSite: 'Register site',
  editSite: 'Edit site',
  import: 'Import sites',
  refresh: 'Refresh saved data',
  retry: 'Retry',
  search: 'Search',
  searchSites: 'Site, origin, wallet or channel',
  searchAssets: 'Search by name',
  reset: 'Reset filters',
  allCategories: 'All categories',
  allStates: 'All states',
  allRisks: 'All risks',
  category: 'Category',
  stateLabel: 'Registration',
  riskLabel: 'Risk',
  rateWindow: 'Measurement window',
  automatic: 'Auto',
  site: 'Site',
  siteDetails: 'View site',
  openSite: 'Open homepage',
  assets: 'Assets',
  wallets: 'Wallets',
  channels: 'Channels',
  wallet: 'Wallet',
  account: 'Channel',
  rates: 'Observed wallet spend',
  perHour: '/ h',
  walletCount: 'wallets',
  channelCount: 'channels',
  attentionWallets: 'wallets need attention',
  unknownWallets: 'wallets without a fresh balance',
  offlineChannels: 'channels unavailable for scheduling',
  unverifiedChannels: 'channels without confirmed wallet membership',
  generated: 'Read at',
  noSites: 'No sites match these filters.',
  noCatalog: 'No upstream sites or wallet channels yet.',
  loadFailed: 'Could not load site data.',
  writeFailed: 'Could not confirm the change. Refresh and check its status.',
  loading: 'Loading…',
  working: 'Working…',
  back: 'Back to sites',
  name: 'Site name',
  origin: 'Site origin',
  originHint: 'Use the full origin including its protocol and any non-default port.',
  notes: 'Internal notes',
  save: 'Save',
  cancel: 'Cancel',
  remove: 'Remove',
  previous: 'Previous',
  next: 'Next',
  noWallets: 'No confirmed wallets at this site.',
  noChannels: 'No channels at this site.',
  details: 'Details',
  useWallet: 'Balance settings',
  history: 'Balance history',
  historyHelp: 'Recent saved samples for the current wallet identity and unit.',
  noHistory: 'No matching balance samples have been saved.',
  source: 'Source',
  reading: 'Balance',
  checkedAt: 'Last successful reading',
  rate: 'Observed per hour',
  runway: 'Estimated hours left',
  belowThreshold: 'At or below alert threshold',
  representative: 'Query channel',
  members: 'Wallet members',
  linkedByOperator: 'Manually assigned',
  linkedAssets: 'Assigned to this site',
  availableAssets: 'Find existing assets',
  ownedBySite: 'Assigned to another site',
  deletedAsset: 'Asset unavailable',
  addLink: 'Assign',
  removeLink: 'Unassign',
  noAssets: 'No matching assets.',
  noLinks: 'No manual assignments.',
  archiveHint: 'Restore the site to add assignments.',
  linkedAssetsHint: 'Assignments classify assets here. Wallet membership is managed in Balance settings.',
  confirmedWallet: 'Confirmed wallet',
  sameSiteCandidate: 'Candidate channel',
  individualChannel: 'Independent channel',
  reference: 'Channel reading',
  available: 'Schedulable',
  unavailable: 'Unavailable',
  showUsage: 'Load today’s local usage',
  usage: 'Local usage',
  requests: 'Requests',
  accountedCost: 'Account cost (USD)',
  usageUnavailable: 'Usage unavailable',
  notices: 'Internal announcements',
  activity: 'Activity',
  assignments: 'Assignments',
  noNotices: 'No internal announcements.',
  noActivity: 'No recorded site changes.',
  addNotice: 'Add announcement',
  editNotice: 'Edit announcement',
  noticeTitle: 'Title',
  noticeBody: 'Content',
  removeNotice: 'Remove this announcement?',
  importText: 'Site catalog JSON',
  importHelp: 'Import up to 50 new sites. An entry may reference existing wallet or channel IDs.',
  chooseFile: 'Choose a JSON file',
  preview: 'Preview',
  applyImport: 'Create new sites',
  importInvalid: 'Enter a JSON object with a non-empty sites array.',
  importTooLarge: 'This file exceeds the import size limit.',
  importComplete: 'Import applied',
  importRow: 'Row',
  result: 'Result',
  openBalanceOverview: 'Upstream balances',
  states: { active: 'Registered', archived: 'Archived', discovered: 'Discovered', unassigned: 'Pending classification' },
  risks: { attention: 'Needs attention', unverified: 'Needs review', clear: 'Clear', empty: 'No assets' },
  balanceStatus: {
    ready: 'Current', low: 'Low balance', stale: 'Stale', error: 'Last query failed',
    pending: 'Awaiting data', rebind_required: 'Re-verification needed', unit_unconfirmed: 'Unit unconfirmed'
  },
  sources: { automatic: 'Native wallet query', portal: 'Connected balance source', none: 'Unavailable' },
  actions: {
    site_created: 'Registered site', site_updated: 'Updated site', site_archived: 'Archived site', site_restored: 'Restored site',
    asset_linked: 'Assigned an asset', asset_unlinked: 'Removed an assignment', site_imported: 'Imported site',
    notice_added: 'Added an announcement', notice_updated: 'Edited an announcement', notice_deleted: 'Removed an announcement'
  },
  importStatus: {
    ready: 'Ready to create', existing: 'Already registered', invalid_site: 'Invalid site fields',
    duplicate_origin: 'Repeated origin', invalid_asset: 'Invalid or repeated asset reference',
    asset_owned: 'An asset is already assigned', duplicate_asset: 'Asset is repeated across sites',
    asset_missing: 'Referenced asset was not found', created: 'Created'
  },
  errors: {
    site_invalid: 'Check the site fields and try again.',
    site_origin_invalid: 'Use a site origin without credentials, a path, a query, or a fragment.',
    site_revision_changed: 'The record changed. Refresh before saving again.',
    site_origin_exists: 'This origin is already registered.',
    site_asset_owned: 'This asset is assigned to another site.',
    site_archived: 'Restore this site before assigning assets.',
    site_import_changed: 'The import could not be applied. Run the preview again.',
    site_not_found: 'The requested site or asset is no longer available.'
  }
}

const zh: typeof en = {
  heading: '上游资产与站点',
  addSite: '登记站点',
  editSite: '编辑站点',
  import: '导入站点',
  refresh: '刷新本地数据',
  retry: '重试',
  search: '搜索',
  searchSites: '站点、地址、钱包或渠道',
  searchAssets: '按名称搜索',
  reset: '清除筛选',
  allCategories: '全部分类',
  allStates: '全部状态',
  allRisks: '全部风险',
  category: '分类',
  stateLabel: '登记状态',
  riskLabel: '风险',
  rateWindow: '耗用窗口',
  automatic: '自动',
  site: '站点',
  siteDetails: '查看站点',
  openSite: '打开站点首页',
  assets: '资产',
  wallets: '钱包',
  channels: '渠道',
  wallet: '钱包',
  account: '渠道',
  rates: '钱包实测耗用',
  perHour: '/ 小时',
  walletCount: '个钱包',
  channelCount: '个渠道',
  attentionWallets: '个钱包待处理',
  unknownWallets: '个钱包缺少新鲜余额',
  offlineChannels: '个渠道当前不可调度',
  unverifiedChannels: '个渠道未确认钱包归属',
  generated: '读取时间',
  noSites: '没有符合筛选条件的站点。',
  noCatalog: '暂无站点或钱包渠道。',
  loadFailed: '读取站点数据失败。',
  writeFailed: '未能确认操作结果，请刷新后核对。',
  loading: '加载中…',
  working: '处理中…',
  back: '返回站点列表',
  name: '站点名称',
  origin: '站点地址',
  originHint: '填写协议与完整主机，使用非默认端口时一并填写。',
  notes: '内部备注',
  save: '保存',
  cancel: '取消',
  remove: '移除',
  previous: '上一页',
  next: '下一页',
  noWallets: '这个站点暂无已确认钱包。',
  noChannels: '这个站点暂无渠道。',
  details: '详情',
  useWallet: '余额配置',
  history: '余额历史',
  historyHelp: '当前钱包身份和单位对应的近期本地采样。',
  noHistory: '暂无匹配的余额采样。',
  source: '来源',
  reading: '余额',
  checkedAt: '最近成功查询',
  rate: '实测每小时耗用',
  runway: '预计可用小时',
  belowThreshold: '已达到或低于告警阈值',
  representative: '查询渠道',
  members: '钱包成员',
  linkedByOperator: '人工归类',
  linkedAssets: '本站已绑定',
  availableAssets: '查找已有资产',
  ownedBySite: '已绑定到其他站点',
  deletedAsset: '资产已不可用',
  addLink: '绑定',
  removeLink: '解除绑定',
  noAssets: '暂无匹配资产。',
  noLinks: '暂无人工绑定。',
  archiveHint: '恢复站点后可添加绑定。',
  linkedAssetsHint: '绑定用于站点归类。钱包成员在余额配置中维护。',
  confirmedWallet: '已确认钱包',
  sameSiteCandidate: '待确认候选',
  individualChannel: '独立渠道',
  reference: '渠道参考读数',
  available: '可调度',
  unavailable: '不可调度',
  showUsage: '读取今日站内用量',
  usage: '站内用量',
  requests: '请求数',
  accountedCost: '账号费用（USD）',
  usageUnavailable: '用量暂不可用',
  notices: '内部公告',
  activity: '操作历史',
  assignments: '资产绑定',
  noNotices: '暂无内部公告。',
  noActivity: '暂无站点变更记录。',
  addNotice: '录入公告',
  editNotice: '编辑公告',
  noticeTitle: '标题',
  noticeBody: '正文',
  removeNotice: '移除这条公告？',
  importText: '站点目录 JSON',
  importHelp: '批量登记最多 50 个新站点，可引用已有钱包或渠道 ID。',
  chooseFile: '选择 JSON 文件',
  preview: '预览',
  applyImport: '登记新站点',
  importInvalid: '请输入含非空 sites 数组的 JSON 对象。',
  importTooLarge: '文件超过导入大小限制。',
  importComplete: '导入已完成',
  importRow: '行',
  result: '结果',
  openBalanceOverview: '上游余额',
  states: { active: '已登记', archived: '已归档', discovered: '自动发现', unassigned: '待归类' },
  risks: { attention: '待处理', unverified: '待确认', clear: '正常', empty: '暂无资产' },
  balanceStatus: {
    ready: '当前有效', low: '余额偏低', stale: '已过期', error: '最近查询失败',
    pending: '等待数据', rebind_required: '需要重新验证', unit_unconfirmed: '单位待确认'
  },
  sources: { automatic: '原生钱包查询', portal: '已接入余额来源', none: '暂无来源' },
  actions: {
    site_created: '登记站点', site_updated: '更新站点', site_archived: '归档站点', site_restored: '恢复站点',
    asset_linked: '绑定资产', asset_unlinked: '解除资产绑定', site_imported: '导入站点',
    notice_added: '录入公告', notice_updated: '编辑公告', notice_deleted: '移除公告'
  },
  importStatus: {
    ready: '可以登记', existing: '已登记', invalid_site: '站点字段无效',
    duplicate_origin: '站点地址重复', invalid_asset: '资产引用无效或重复',
    asset_owned: '资产已被其他站点绑定', duplicate_asset: '资产在多个站点重复出现',
    asset_missing: '找不到引用的资产', created: '已登记'
  },
  errors: {
    site_invalid: '请检查输入字段后重试。',
    site_origin_invalid: '地址只填写站点来源，请去除凭据、路径、查询和片段。',
    site_revision_changed: '记录已变化，请刷新后再保存。',
    site_origin_exists: '这个站点地址已经登记。',
    site_asset_owned: '这个资产已归类到其他站点。',
    site_archived: '恢复这个站点后可绑定资产。',
    site_import_changed: '导入未能应用，请重新预览。',
    site_not_found: '请求的站点或资产已不可用。'
  }
}

export function useSiteText() {
  const { locale, t } = useI18n()
  const copy = computed(() => locale.value.startsWith('zh') ? zh : en)
  const numberFormat = computed(() => new Intl.NumberFormat(locale.value, { maximumSignificantDigits: 5 }))
  const dateFormat = computed(() => new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }))
  function formatTime(value?: string) {
    if (!value || !Number.isFinite(Date.parse(value))) return '—'
    return dateFormat.value.format(new Date(value))
  }
  function formatNumber(value?: number | null) {
    return value != null && Number.isFinite(value) ? numberFormat.value.format(value) : '—'
  }
  function formatRate(rate: SiteRate) {
    return `${formatNumber(rate.per_hour)} ${rate.unit} ${copy.value.perHour} · ${rate.window}`
  }
  function errorText(error: unknown, write = false) {
    if (isStepUpBlocked(error)) {
      return t(stepUpBlockReason(error) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
    }
    const failure = error as { reason?: string; code?: string } | undefined
    const known = copy.value.errors as Record<string, string | undefined>
    return known[failure?.reason ?? ''] ?? known[failure?.code ?? ''] ??
      (write ? copy.value.writeFailed : copy.value.loadFailed)
  }
  return { copy, formatTime, formatNumber, formatRate, errorText }
}

export function useSiteRead<T>() {
  const data = shallowRef<T>()
  const pending = ref(false)
  const error = shallowRef<unknown>()
  let current: AbortController | undefined
  function cancel() {
    current?.abort()
    current = undefined
    pending.value = false
  }
  function clear() {
    cancel()
    data.value = undefined
    error.value = undefined
  }
  async function load(request: (signal: AbortSignal) => Promise<T>, retain = false) {
    cancel()
    if (!retain) data.value = undefined
    const controller = new AbortController()
    current = controller
    pending.value = true
    error.value = undefined
    try {
      const result = await request(controller.signal)
      if (current !== controller) return
      data.value = result
      return result
    } catch (cause) {
      if (current === controller) error.value = cause
    } finally {
      if (current === controller) {
        current = undefined
        pending.value = false
      }
    }
  }
  onScopeDispose(cancel)
  return { data, pending, error, load, clear }
}

export function useSiteWrite(stepUp: StepUpController) {
  const busy = ref(false)
  const failure = shallowRef<unknown>()
  async function write<T>(request: () => Promise<T>) {
    if (busy.value) return
    busy.value = true
    failure.value = undefined
    try {
      return await stepUp.run(request)
    } catch (cause) {
      if (!isStepUpCancelled(cause)) failure.value = cause
    } finally {
      busy.value = false
    }
  }
  return { busy, failure, write }
}

export function boundedSitePage(current: number, page: Pick<SitePage<unknown>, 'total' | 'page_size'>) {
  return Math.min(current, Math.max(1, Math.ceil(page.total / page.page_size)))
}
