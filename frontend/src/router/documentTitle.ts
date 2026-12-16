import type { RouteLocationNormalizedLoaded } from 'vue-router'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { resolveRouteDocumentTitle } from './title'

/** 导航成功、首屏语言或站点设置就绪时，按当前用户可见的菜单重新计算标题。 */
export function applyDocumentTitle(
  route: Pick<RouteLocationNormalizedLoaded, 'name' | 'params' | 'meta'>,
): void {
  const { cachedPublicSettings, siteName } = useAppStore()
  const customMenuItems = [
    ...(cachedPublicSettings?.custom_menu_items ?? []),
    ...(useAuthStore().isAdmin ? useAdminSettingsStore().customMenuItems : []),
  ]
  document.title = resolveRouteDocumentTitle(route, siteName, customMenuItems, {
    billingMode: resolveSiteBillingMode(cachedPublicSettings),
  })
}
