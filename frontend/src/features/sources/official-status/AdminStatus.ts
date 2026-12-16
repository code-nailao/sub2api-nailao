import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { statusCopy, type OfficialPage } from './officialStatus'

export const MAX_ITEMS = 32
export const STATUS_FEED = '/api/v2/status.json'
export const statusGroups = ['global', 'regional', 'gateway'] as const

export interface AdminStatusItem extends Pick<OfficialPage, 'id' | 'name' | 'group' | 'platform' | 'url'> {
  feed: '' | typeof STATUS_FEED
  enabled: boolean
}

export interface AdminStatusConfig {
  enabled: boolean
  items: AdminStatusItem[]
  revision: string
}

export function validStatusName(value: string) {
  return typeof value === 'string' && !!value.trim() && [...value].length <= 80 && !/\p{Cc}/u.test(value)
}

export function validStatusUrl(value: string) {
  if (typeof value !== 'string' || new TextEncoder().encode(value).length > 1024 ||
    !/^https:\/\/[^/]+/i.test(value) || /[\\?#\s]/.test(value)) return false
  try {
    const url = new URL(value)
    return !url.username && !url.password && !url.port && /\.[a-z]{2,}$/i.test(url.hostname) &&
      !/\.(local|internal)$/i.test(url.hostname)
  } catch {
    return false
  }
}

// The admin API replaces the entire directory. Never edit or resubmit a partial response.
export function validConfig(config: AdminStatusConfig) {
  return typeof config?.enabled === 'boolean' && typeof config.revision === 'string' && !!config.revision.trim() &&
    Array.isArray(config.items) && config.items.length <= MAX_ITEMS &&
    config.items.every(item => typeof item?.id === 'string' && /^[a-z0-9_-]{1,64}$/.test(item.id) &&
      validStatusName(item.name) && typeof item.enabled === 'boolean' && statusGroups.includes(item.group) &&
      typeof item.platform === 'string' && (!item.platform || /^[a-z][a-z0-9_-]{0,63}$/.test(item.platform)) &&
      (item.feed === '' || item.feed === STATUS_FEED) && validStatusUrl(item.url)) &&
    new Set(config.items.map(item => item.id)).size === config.items.length
}

const copy = {
  zh: {
    ...statusCopy.zh,
    visibility: '在用户端显示',
    hint: '只展示已启用的状态页，关闭后仍保留配置。',
    order: '显示顺序', drag: '拖动手柄或用上下箭头调整顺序',
    add: '新增状态页', edit: '编辑状态页', name: '显示名称', url: '官方状态页链接',
    group: '分区', platform: '平台映射', none: '不映射', access: '接入方式',
    redirect: '仅跳转', sync: '同步状态', enable: '启用',
    urlHint: '填写公开的 HTTPS 链接，不含账号、参数或片段，最长 1024 字节。',
    feedHint: '同步状态时，系统从同一域名读取',
    mappingHint: '同一平台仅有一个已启用的状态页时，对应的渠道分类会显示官方链接。',
    invalidName: '请填写 1 至 80 个字符的显示名称。',
    remove: (name: string) => '确定删除「' + name + '」？保存后生效。',
    loadError: '无法读取官方状态配置。', saveError: '保存失败，草稿已保留。请检查配置后重试。',
    conflict: '配置已被其他人更新。草稿已保留，请记录修改后重新加载。',
    reload: '重新加载', discard: '重新加载成功后将丢弃当前草稿，确定继续？',
    unsaved: '未保存', saved: '已保存',
  },
  en: {
    ...statusCopy.en,
    visibility: 'Show to users',
    hint: 'Only enabled pages are shown. Turning this off keeps the configuration.',
    order: 'Display order', drag: 'Drag the handles or use the arrows to reorder pages',
    add: 'Add page', edit: 'Edit page', name: 'Display name', url: 'Official status page URL',
    group: 'Group', platform: 'Platform mapping', none: 'Unmapped', access: 'Access',
    redirect: 'Link only', sync: 'Sync status', enable: 'Enable',
    urlHint: 'Use a public HTTPS URL of up to 1024 bytes without credentials, query parameters or fragments.',
    feedHint: 'Status sync reads the following path on the same domain',
    mappingHint: 'A matching channel category links to the official page when exactly one page is enabled for its platform.',
    invalidName: 'Enter a name with 1 to 80 characters.',
    remove: (name: string) => 'Remove “' + name + '”? This takes effect when you save.',
    loadError: 'Could not load official status settings.', saveError: 'Save failed. Your draft is intact. Check the settings and try again.',
    conflict: 'Someone else updated the settings. Your draft is intact. Note your changes before reloading.',
    reload: 'Reload', discard: 'A successful reload will discard your current draft. Continue?',
    unsaved: 'Unsaved', saved: 'Saved',
  },
}

export function useAdminStatusText() {
  const { locale } = useI18n()
  return computed(() => copy[locale.value.startsWith('zh') ? 'zh' : 'en'])
}
