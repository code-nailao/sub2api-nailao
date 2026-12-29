<template>
  <header class="glass sticky top-0 z-30 border-b border-gray-200/50 dark:border-dark-700/50">
    <div class="flex h-16 items-center justify-between gap-2 px-2 sm:px-4 md:px-6">
      <!-- Left: Mobile Menu Toggle + Page Title -->
      <div class="flex min-w-0 items-center gap-2 sm:gap-4">
        <button
          ref="menuTrigger"
          aria-controls="console-sidebar"
          :aria-expanded="appStore.mobileOpen"
          @click="toggleMobileSidebar"
          class="btn-ghost btn-icon lg:hidden"
          :aria-label="t('common.toggleMenu')"
        >
          <Icon name="menu" size="md" />
        </button>

        <div :class="hidePageTitle ? 'sr-only' : 'hidden min-w-0 lg:block'">
          <h1 :title="pageTitle" class="truncate text-lg font-semibold text-gray-900 dark:text-white">
            {{ pageTitle }}
          </h1>
          <p v-if="pageDescription" :title="pageDescription" class="truncate text-xs text-gray-500 dark:text-dark-400">
            {{ pageDescription }}
          </p>
        </div>
      </div>

      <!-- Header actions and account menu -->
      <div class="flex min-w-0 items-center gap-1 sm:gap-3 lg:shrink-0">
        <!-- Docs Link -->
        <a
          v-if="docUrl"
          :href="docUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="hidden items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm font-medium text-gray-600 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white sm:flex"
        >
          <Icon name="book" size="sm" />
          <span class="hidden sm:inline">{{ t('nav.docs') }}</span>
        </a>

        <!-- Model Plaza Entry (icon only below sm) -->
        <router-link
          v-if="user && canAccessPersonal && modelPlazaEnabled"
          :class="{
            'lg:hidden': sidebarExpanded && !authStore.isSimpleMode,
            'max-[420px]:hidden': !authStore.isSimpleMode && needsWalletSpace,
          }"
          :to="{ path: '/model-plaza', query: { embedded: '1' } }"
          :title="t('nav.modelPlaza')"
          :aria-label="t('nav.modelPlaza')"
          class="flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-sm font-medium text-gray-600 transition-colors hover:bg-gray-100 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
        >
          <Icon name="grid" size="sm" />
          <span class="hidden sm:inline">{{ t('nav.modelPlaza') }}</span>
        </router-link>

        <!-- Subscription Progress (for users with active subscriptions; not mounted at all when the feature is off) -->
        <SubscriptionProgressMini v-if="user && canAccessPersonal && subscriptionFeatureEnabled" />

        <ConsoleHeaderActions
          v-if="user"
          :balance="availableBalance"
          :frozen="frozenBalance"
          :recharge="canRecharge"
          :wallet-lights="authStore.isAdmin || canRecharge"
        />

        <!-- The account stays in the footer at every width. Keep logout accessible without personal navigation. -->
        <Teleport v-if="user" defer to="#console-account-slot" :disabled="!canAccessPersonal">
          <div ref="dropdownRef" class="relative" @keydown.esc="dismissDropdown" @focusout="onFocusOut">
            <button
              ref="accountTrigger"
              type="button"
              class="account-trigger flex items-center gap-2 rounded-xl p-1.5 transition-colors hover:bg-gray-100 motion-reduce:transition-none dark:hover:bg-dark-800"
              :aria-expanded="dropdownOpen"
              :title="canAccessPersonal ? displayName : undefined"
              @click="toggleDropdown"
              @keydown.down.prevent="focusAccountAction(false)"
              @keydown.up.prevent="focusAccountAction(true)"
              :aria-label="t('common.userMenu')"
            >
              <div class="account-avatar flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-gradient-to-br from-primary-500 to-primary-600 text-sm font-medium text-white shadow-sm">
                <img
                  v-if="avatarUrl"
                  :src="avatarUrl"
                  :alt="displayName"
                  class="h-full w-full object-cover"
                >
                <span v-else>{{ userInitials }}</span>
              </div>
              <span v-if="sidebarExpanded" class="min-w-0 truncate text-sm font-medium">{{ displayName }}</span>
              <div v-else-if="!canAccessPersonal" class="hidden text-left md:block">
                <div class="text-sm font-medium text-gray-900 dark:text-white">
                  {{ displayName }}
                </div>
                <div class="text-xs text-gray-500 dark:text-dark-400">
                  {{ t('admin.users.roles.' + user.role) }}
                </div>
              </div>
              <Icon v-if="!canAccessPersonal" name="chevronDown" size="sm" class="hidden text-gray-400 md:block" />
              <Icon v-else-if="sidebarExpanded" :name="dropdownOpen ? 'chevronDown' : 'chevronUp'" size="xs" class="ml-auto shrink-0" />
            </button>

            <!-- Dropdown Menu -->
            <transition name="dropdown">
              <AccountMenu v-if="dropdownOpen" ref="accountMenu" :desktop="desktop"
                :class="canAccessPersonal ? 'bottom-full left-0 mb-2' : 'right-0 top-full mt-2'">
                <!-- User Info -->
                <div class="border-b border-gray-100 px-4 py-3 dark:border-dark-700">
                  <div class="text-sm font-medium text-gray-900 dark:text-white">
                    {{ displayName }}
                  </div>
                  <div class="text-xs text-gray-500 dark:text-dark-400">{{ user.email }}</div>
                </div>

                <!-- Keep the balance breakdown available on touch devices without hover. -->
                <div v-if="!desktop" class="border-b border-gray-100 px-4 py-2 dark:border-dark-700 sm:hidden">
                  <div class="text-xs text-gray-500 dark:text-dark-400">
                    {{ t('common.balance') }}
                  </div>
                  <div class="text-sm font-semibold text-primary-600 dark:text-primary-400">
                    {{ formatHeaderMoney(availableBalance) }}
                  </div>
                  <div v-if="frozenBalance > 0" class="mt-1 text-xs text-amber-600 dark:text-amber-300">
                    {{ t('common.frozenBalance') }} {{ formatHeaderMoney(frozenBalance) }}
                  </div>
                </div>

                <div v-if="canAccessPersonal" class="py-1">
                  <router-link to="/profile" @click="closeAccountMenu" class="dropdown-item">
                    <Icon name="user" size="sm" />
                    {{ t('nav.profile') }}
                  </router-link>

                  <router-link to="/profile?tab=notifications" @click="closeAccountMenu" class="dropdown-item">
                    <Icon name="bell" size="sm" />
                    {{ t('nav.balanceAlerts') }}
                  </router-link>
                  <router-link to="/keys" @click="closeAccountMenu" class="dropdown-item">
                    <Icon name="key" size="sm" />
                    {{ t('nav.apiKeys') }}
                  </router-link>
                </div>

                <template #footer>
                  <div v-if="docUrl" class="border-t border-gray-100 py-1 dark:border-dark-700">
                    <a :href="docUrl" target="_blank" rel="noopener noreferrer" class="dropdown-item" @click="closeAccountMenu">
                      <Icon name="book" size="sm" aria-hidden="true" />
                      {{ t('nav.docs') }}
                    </a>
                  </div>
                  <!-- Contact Support (only show if configured) -->
                  <div
                    v-if="contactInfo"
                    class="border-t border-gray-100 px-4 py-2.5 dark:border-dark-700"
                  >
                    <div class="flex items-center gap-2 text-xs text-gray-500 dark:text-gray-400">
                      <Icon name="chat" size="sm" class="shrink-0" aria-hidden="true" />
                      <span class="shrink-0">{{ t('common.contactSupport') }}</span>
                      <span class="min-w-0 font-medium text-gray-700 dark:text-gray-300">{{
                        contactInfo
                      }}</span>
                    </div>
                  </div>

                  <div v-if="showOnboardingButton" class="border-t border-gray-100 py-1 dark:border-dark-700">
                    <button @click="handleReplayGuide" class="dropdown-item w-full">
                      <Icon name="questionCircle" size="sm" aria-hidden="true" />
                      {{ $t('onboarding.restartTour') }}
                    </button>
                  </div>

                  <div class="border-t border-gray-100 py-1 dark:border-dark-700">
                    <button
                      @click="handleLogout"
                      class="dropdown-item w-full text-red-600 hover:bg-red-50 dark:text-red-400 dark:hover:bg-red-900/20"
                    >
                      <svg
                        class="h-4 w-4"
                        fill="none"
                        viewBox="0 0 24 24"
                        stroke="currentColor"
                        stroke-width="1.5"
                      >
                        <path
                          stroke-linecap="round"
                          stroke-linejoin="round"
                          d="M15.75 9V5.25A2.25 2.25 0 0013.5 3h-6a2.25 2.25 0 00-2.25 2.25v13.5A2.25 2.25 0 007.5 21h6a2.25 2.25 0 002.25-2.25V15M12 9l-3 3m0 0l3 3m-3-3h12.75"
                        />
                      </svg>
                      {{ t('nav.logout') }}
                    </button>
                  </div>
                </template>
              </AccountMenu>
            </transition>
          </div>
        </Teleport>
      </div>
    </div>
  </header>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onBeforeUnmount, watch } from 'vue'
import { useMediaQuery } from '@vueuse/core'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore, useAuthStore, useOnboardingStore } from '@/stores'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import { formatHeaderMoney } from '@/features/sources/console/navigation'
import AccountMenu from '@/features/sources/console/AccountMenu.vue'
import ConsoleHeaderActions from '@/features/sources/console/ConsoleHeaderActions.vue'
import SubscriptionProgressMini from '@/components/common/SubscriptionProgressMini.vue'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { resolveRouteMetaKeys } from '@/router/title'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'

const router = useRouter()
withDefaults(defineProps<{ hidePageTitle?: boolean }>(), { hidePageTitle: false })

const route = useRoute()
const { t } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()
const onboardingStore = useOnboardingStore()

const user = computed(() => authStore.user)
const desktop = useMediaQuery('(min-width: 1024px)')
const canAccessPersonal = computed(() => authStore.isAdmin || !appStore.backendModeEnabled)
const sidebarExpanded = computed(() => canAccessPersonal.value && (!desktop.value || !appStore.sidebarCollapsed))
// The admin header wallet is read-only, even when the personal payment page is enabled.
const canRecharge = computed(() =>
  user.value?.role === 'user' && canAccessPersonal.value && !authStore.isSimpleMode
  && isFeatureFlagEnabled(FeatureFlags.payment) && !appStore.cachedPublicSettings?.payment_balance_disabled
)
const menuTrigger = ref<HTMLButtonElement | null>(null)
const accountTrigger = ref<HTMLButtonElement | null>(null)
const accountMenu = ref<InstanceType<typeof AccountMenu> | null>(null)
const dropdownOpen = ref(false)
watch([desktop, canAccessPersonal, sidebarExpanded, () => user.value?.id, () => route.fullPath], closeDropdown)
watch(() => appStore.mobileOpen, open => {
  closeDropdown()
  if (!open && !desktop.value) menuTrigger.value?.focus({ preventScroll: true })
})
const dropdownRef = ref<HTMLElement | null>(null)
const contactInfo = computed(() => appStore.contactInfo)
const docUrl = computed(() => sanitizeUrl(appStore.docUrl))
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))
const avatarUrl = computed(() => user.value?.avatar_url?.trim() || '')
const availableBalance = computed(() => Number(user.value?.balance || 0))
const frozenBalance = computed(() => Number(user.value?.frozen_balance || 0))
// On narrow phones the plaza is also in the sidebar. Leave space for the full wallet amount.
const needsWalletSpace = computed(() => frozenBalance.value > 0 || formatHeaderMoney(availableBalance.value).length > 7)

// 只在标准模式的管理员下显示新手引导按钮
const showOnboardingButton = computed(() => {
  return !authStore.isSimpleMode && user.value?.role === 'admin'
})

const userInitials = computed(() => {
  if (!user.value) return ''
  // Prefer username, fallback to email
  if (user.value.username) {
    return user.value.username.substring(0, 2).toUpperCase()
  }
  if (user.value.email) {
    // Get the part before @ and take first 2 chars
    const localPart = user.value.email.split('@')[0]
    return localPart.substring(0, 2).toUpperCase()
  }
  return ''
})

const displayName = computed(() => {
  if (!user.value) return ''
  return user.value.username || user.value.email?.split('@')[0] || ''
})

// 订阅功能关闭时不挂载顶栏订阅徽章（组件 onMounted 会拉取订阅接口）。
const subscriptionFeatureEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.subscription))

// /purchase 的标题/描述随站点计费模式切换，与 document.title 共用同一解析。
const routeMetaKeys = computed(() => resolveRouteMetaKeys(route, {
  billingMode: resolveSiteBillingMode(appStore.cachedPublicSettings),
}))

const pageTitle = computed(() => {
  // For custom pages, use the menu item's label instead of generic "自定义页面"
  if (route.name === 'CustomPage') {
    const id = route.params.id as string
    const publicItems = appStore.cachedPublicSettings?.custom_menu_items ?? []
    const menuItem = publicItems.find((item) => item.id === id)
      ?? (authStore.isAdmin ? adminSettingsStore.customMenuItems.find((item) => item.id === id) : undefined)
    if (menuItem?.label) return menuItem.label
  }
  const titleKey = routeMetaKeys.value.titleKey
  if (titleKey) {
    return t(titleKey)
  }
  return (route.meta.title as string) || ''
})

const pageDescription = computed(() => {
  const descKey = routeMetaKeys.value.descriptionKey
  if (descKey) {
    return t(descKey)
  }
  return (route.meta.description as string) || ''
})

async function toggleMobileSidebar() {
  appStore.toggleMobileSidebar()
  await nextTick()
  if (appStore.mobileOpen) document.getElementById('console-sidebar')?.focus({ preventScroll: true })
}

function toggleDropdown() {
  dropdownOpen.value = !dropdownOpen.value
  if (dropdownOpen.value) accountTrigger.value?.focus({ preventScroll: true })
}

async function focusAccountAction(last: boolean) {
  dropdownOpen.value = true
  await nextTick()
  accountMenu.value?.focusAction(last)
}

function closeDropdown() {
  dropdownOpen.value = false
}

function closeAccountMenu() {
  closeDropdown()
  if (appStore.mobileOpen) appStore.setMobileOpen(false)
}

function dismissDropdown(event: KeyboardEvent) {
  if (!dropdownOpen.value) return
  event.stopPropagation()
  event.preventDefault()
  if (accountMenu.value?.back()) return
  closeDropdown()
  accountTrigger.value?.focus({ preventScroll: true })
}

function onFocusOut(event: FocusEvent) {
  if (event.relatedTarget instanceof Node && !dropdownRef.value?.contains(event.relatedTarget)) closeDropdown()
}

async function handleLogout() {
  closeAccountMenu()
  try {
    await authStore.logout()
  } catch (error) {
    // Ignore logout errors - still redirect to login
    console.error('Logout error:', error)
  }
  await router.push('/login')
}

function handleReplayGuide() {
  closeAccountMenu()
  onboardingStore.replay()
}

function handleClickOutside(event: MouseEvent) {
  if (dropdownRef.value && !event.composedPath().includes(dropdownRef.value)) {
    closeDropdown()
  }
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleClickOutside)
})
</script>

<style scoped>
.dropdown-leave-active { pointer-events: none; }
@media (prefers-reduced-motion: no-preference) {
  .dropdown-enter-active, .dropdown-leave-active { transition: opacity 120ms ease; }
  .dropdown-enter-from, .dropdown-leave-to { opacity: 0; }
}
</style>
