<template>
  <AppLayout
    :mode="studioLayoutMode"
    :class="{ 'sources-console': studioLayoutMode === 'studio-standalone' }"
  >
    <div class="custom-page-layout" :class="{ 'studio-page-layout': managedWorkspacePage, 'welfare-page-layout': welfarePage }">
      <div class="flex-1 min-h-0 overflow-hidden" :class="{ card: !managedWorkspacePage && !welfarePage }">
        <div v-if="loading" class="flex h-full items-center justify-center py-12">
          <div
            :class="managedWorkspacePage ? 'studio-loading-mark' : 'h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent'"
          ></div>
        </div>

        <div
          v-else-if="!menuItem"
          class="flex h-full items-center justify-center p-10 text-center"
        >
          <div class="max-w-md">
            <div
              class="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-full bg-gray-100 dark:bg-dark-700"
            >
              <Icon name="link" size="lg" class="text-gray-400" />
            </div>
            <h3 class="text-lg font-semibold text-gray-900 dark:text-white">
              {{ t('customPage.notFoundTitle') }}
            </h3>
            <p class="mt-2 text-sm text-gray-500 dark:text-dark-400">
              {{ t('customPage.notFoundDesc') }}
            </p>
          </div>
        </div>

        <!-- Markdown mode with TOC -->
        <div v-else-if="isMarkdownMode" class="flex h-full overflow-hidden">
          <!-- TOC Sidebar -->
          <aside
            v-show="tocVisible"
            class="toc-sidebar"
          >
            <div class="toc-header">
              <span class="toc-title">{{ t('customPage.tableOfContents') }}</span>
              <button class="toc-close-btn" @click="tocVisible = false">
                <svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 18l-6-6 6-6"/></svg>
              </button>
            </div>
            <nav class="toc-nav">
              <a
                v-for="item in tocItems"
                :key="item.id"
                :href="'#' + item.id"
                class="toc-item"
                :class="[
                  `toc-level-${item.level}`,
                  { 'toc-active': activeHeadingId === item.id }
                ]"
                @click.prevent="scrollToHeading(item.id)"
              >
                {{ item.text }}
              </a>
            </nav>
          </aside>

          <!-- TOC Toggle Button (when collapsed) -->
          <button
            v-show="!tocVisible && tocItems.length > 0"
            class="toc-toggle-btn"
            @click="tocVisible = true"
          >
            <svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h18M3 6h18M3 18h18"/></svg>
            <span class="ml-1 text-xs">{{ t('customPage.tableOfContents') }}</span>
          </button>

          <!-- Content -->
          <div
            ref="markdownContainer"
            class="markdown-page-content flex-1 h-full overflow-auto p-6 md:p-10"
            v-html="renderedHtml"
            @scroll="onContentScroll"
          ></div>
        </div>

        <!-- URL not configured -->
        <div v-else-if="!isValidUrl" class="flex h-full items-center justify-center p-10 text-center">
          <div class="max-w-md">
            <div
              class="mx-auto mb-4 flex h-12 w-12 items-center justify-center rounded-full bg-gray-100 dark:bg-dark-700"
            >
              <Icon name="link" size="lg" class="text-gray-400" />
            </div>
            <h3 class="text-lg font-semibold text-gray-900 dark:text-white">
              {{ t('customPage.notConfiguredTitle') }}
            </h3>
            <p class="mt-2 text-sm text-gray-500 dark:text-dark-400">
              {{ t('customPage.notConfiguredDesc') }}
            </p>
          </div>
        </div>

        <!-- Iframe embed mode -->
        <div v-else ref="embedShell" class="custom-embed-shell" :class="{ 'studio-embed-shell': managedWorkspacePage }">
          <a
            v-if="!menuItem?.hide_open_button && (!managedWorkspacePage || studioRecovery)"
            ref="openButton"
            :href="managedWorkspacePage ? studioStandaloneUrl : embeddedUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="btn btn-secondary btn-sm custom-open-fab"
            :style="openButtonPosition ? { left: `${openButtonPosition.x}px`, top: `${openButtonPosition.y}px`, right: 'auto' } : undefined"
            @pointerdown="startButtonDrag"
            @pointermove="moveButtonDrag"
            @pointerup="endButtonDrag"
            @pointercancel="endButtonDrag"
            @lostpointercapture="endButtonDrag"
            @dragstart.prevent
            @click="handleOpenButtonClick"
          >
            <Icon name="externalLink" size="sm" class="mr-1.5" :stroke-width="2" />
            {{ t('customPage.openInNewTab') }}
          </a>
          <div v-if="managedWorkspacePage && !studioFrameLoaded && !studioRecovery" class="studio-loading-state" role="status" aria-live="polite" aria-busy="true">
            <span class="studio-loading-mark" aria-hidden="true"></span>
            <p>{{ studioLabels.loading }}</p>
          </div>
          <div v-if="managedWorkspacePage && studioRecovery" class="studio-recovery-bar" role="status">
            <span>{{ studioLabels.recovery }}</span>
            <button type="button" class="btn btn-secondary btn-sm" @click="retryStudioConnection">{{ studioLabels.retry }}</button>
            <a href="/" class="btn btn-secondary btn-sm">{{ studioLabels.back }}</a>
          </div>
          <iframe
            ref="embeddedFrame"
            :key="menuItemId"
            :src="embeddedUrl"
            :aria-busy="managedWorkspacePage && !studioIntegrated && !studioRecovery ? true : undefined"
            :title="menuItem?.label || studioLabels.loading"
            class="custom-embed-frame"
            allowfullscreen
            @load="handleEmbedLoad"
          ></iframe>
        </div>
      </div>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useResizeObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useAdminSettingsStore } from '@/stores/adminSettings'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { apiClient, buildApiUrl } from '@/api/client'
import { buildEmbeddedUrl, detectTheme } from '@/utils/embedded-url'
import { isWelfareEntry, sendWelfareAppearance } from '@/utils/welfare-embed'
import { createEmbeddedSessionCheckHandler, isEmbeddedSessionPage } from '@/utils/embedded-session'
import { appearance } from '@/features/sources/useAppearance'
import { buildIntelligenceEmbedURL, createIntelligenceAppearanceBridge, isIntelligencePage } from '@/utils/intelligence-embed'
import { buildStudioEmbedURL, buildStudioStandaloneURL, createStudioHostBridge, isStudioPage, isCanvasPage } from '@/utils/studio-embed'
import { marked } from 'marked'
import DOMPurify from 'dompurify'

interface TocItem {
  id: string
  text: string
  level: number
}

const { t, locale } = useI18n()
const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()

const loading = ref(false)
const pageTheme = ref<'light' | 'dark'>('light')
const renderedHtml = ref('')
const markdownContainer = ref<HTMLElement | null>(null)
const tocItems = ref<TocItem[]>([])
const tocVisible = ref(typeof window !== 'undefined' ? window.innerWidth > 768 : true)
const activeHeadingId = ref('')
let themeObserver: MutationObserver | null = null
let stopAppearance: (() => void) | undefined
let markdownRequestVersion = 0

const embedShell = ref<HTMLElement | null>(null)
const embeddedFrame = ref<HTMLIFrameElement | null>(null)
const openButton = ref<HTMLAnchorElement | null>(null)
const openButtonPosition = ref<{ x: number; y: number } | null>(null)
let buttonDrag: { pointerId: number; startX: number; startY: number; x: number; y: number } | null = null
let suppressButtonClick = false

function setOpenButtonPosition(x: number, y: number) {
  const shell = embedShell.value
  const button = openButton.value
  if (!shell || !button) return
  openButtonPosition.value = {
    x: Math.max(0, Math.min(x, shell.clientWidth - button.offsetWidth)),
    y: Math.max(0, Math.min(y, shell.clientHeight - button.offsetHeight)),
  }
}

function startButtonDrag(event: PointerEvent) {
  if (event.button !== 0 || !event.isPrimary || !openButton.value) return
  const button = openButton.value
  suppressButtonClick = false
  buttonDrag = {
    pointerId: event.pointerId, startX: event.clientX, startY: event.clientY,
    x: button.offsetLeft, y: button.offsetTop,
  }
  // Capture keeps receiving moves when the pointer crosses the embedded iframe.
  button.setPointerCapture(event.pointerId)
}

function moveButtonDrag(event: PointerEvent) {
  if (!buttonDrag || event.pointerId !== buttonDrag.pointerId) return
  const dx = event.clientX - buttonDrag.startX
  const dy = event.clientY - buttonDrag.startY
  if (!suppressButtonClick && Math.hypot(dx, dy) < 4) return
  suppressButtonClick = true
  setOpenButtonPosition(buttonDrag.x + dx, buttonDrag.y + dy)
  event.preventDefault()
}

function endButtonDrag(event: PointerEvent) {
  if (!buttonDrag || event.pointerId !== buttonDrag.pointerId) return
  buttonDrag = null
  if (openButton.value?.hasPointerCapture(event.pointerId)) {
    openButton.value.releasePointerCapture(event.pointerId)
  }
}

function handleOpenButtonClick(event: MouseEvent) {
  if (suppressButtonClick && event.detail !== 0) event.preventDefault()
  suppressButtonClick = false
}

useResizeObserver([embedShell, openButton], () => {
  if (openButtonPosition.value) {
    setOpenButtonPosition(openButtonPosition.value.x, openButtonPosition.value.y)
  }
})

const menuItemId = computed(() => route.params.id as string)

const menuItem = computed(() => {
  const id = menuItemId.value
  const publicItems = appStore.cachedPublicSettings?.custom_menu_items ?? []
  const found = publicItems.find((item) => item.id === id) ?? null
  if (found) return found
  if (authStore.isAdmin) {
    return adminSettingsStore.customMenuItems.find((item) => item.id === id) ?? null
  }
  return null
})

const markdownSlug = computed(() => {
  const item = menuItem.value
  if (!item) return ''
  if (item.page_slug) return item.page_slug
  if (item.url?.startsWith('md:')) return item.url.slice(3)
  return ''
})

const isMarkdownMode = computed(() => !!markdownSlug.value)
const welfarePage = computed(() => !isMarkdownMode.value && isWelfareEntry(menuItem.value?.url ?? ''))
const canvasPage = computed(() => !isMarkdownMode.value && isCanvasPage(menuItem.value?.url || '', window.location.origin))
const managedWorkspacePage = computed(() => canvasPage.value || (!isMarkdownMode.value && isStudioPage(menuItem.value?.url || '', window.location.origin)))
const studioIntegrated = ref(false)
const studioFrameLoaded = ref(false)
const studioRecovery = ref(false)
const studioLabels = computed(() => locale.value.startsWith('zh') ? {
  loading: canvasPage.value ? '正在打开无限画布' : '正在打开图片工作台', recovery: '连接尚未就绪，可重试或返回主站。', retry: '重试连接', back: '返回主站',
} : {
  loading: canvasPage.value ? 'Opening infinite canvas' : 'Opening image workspace', recovery: 'Connection is not ready. Retry or return to the main site.', retry: 'Retry connection', back: 'Back to main site',
})
const studioStandaloneUrl = computed(() => buildStudioStandaloneURL(route.path || `/custom/${encodeURIComponent(menuItemId.value)}`, window.location.origin))
const studioShellMode = computed(() => route.query?.studio_view === 'standalone' ? 'standalone' as const : 'embedded' as const)
const studioLayoutMode = computed(() => !managedWorkspacePage.value ? 'default' : studioShellMode.value === 'standalone' ? 'studio-standalone' : 'studio')

const embeddedUrl = computed(() => {
  if (!menuItem.value || isMarkdownMode.value) return ''
  if (managedWorkspacePage.value) return buildStudioEmbedURL(menuItem.value.url)
  if (isIntelligencePage(menuItem.value.url, window.location.origin)) {
    return buildIntelligenceEmbedURL(menuItem.value.url, locale.value)
  }
  // Snapshot the initial palette without making the SSO URL reactive to appearance.
  if (isWelfareEntry(menuItem.value.url)) {
    const { color, mode, isDark } = appearance().state
    const url = new URL(buildEmbeddedUrl(menuItem.value.url, authStore.user?.id, authStore.token, isDark ? 'dark' : 'light', locale.value))
    url.searchParams.set('theme_color', color)
    url.searchParams.set('theme', mode)
    return url.toString()
  }
  return buildEmbeddedUrl(
    menuItem.value.url,
    authStore.user?.id,
    authStore.token,
    pageTheme.value,
    locale.value,
  )
})

const isValidUrl = computed(() => {
  if (isMarkdownMode.value) return false
  const url = embeddedUrl.value
  return url.startsWith('http://') || url.startsWith('https://')
})

const intelligenceAppearance = createIntelligenceAppearanceBridge({
  getFrame: () => embeddedFrame.value,
  isEnabled: () => isIntelligencePage(menuItem.value?.url || '', window.location.origin),
  getState: () => appearance().state,
})

const handleEmbeddedSessionCheck = createEmbeddedSessionCheckHandler({
  getFrame: () => embeddedFrame.value,
  isEnabled: () => isEmbeddedSessionPage(menuItem.value?.url || '', window.location.origin),
  refreshSession: () => apiClient.get('/auth/me'),
})

const studioHost = createStudioHostBridge({
  getFrame: () => embeddedFrame.value,
  isEnabled: () => managedWorkspacePage.value,
  getState: () => ({ shellMode: studioShellMode.value, standaloneUrl: studioStandaloneUrl.value, theme: pageTheme.value, lang: locale.value }),
  onApplied: (ready) => { studioIntegrated.value = ready },
  onRecovery: (needed) => { studioRecovery.value = needed },
})

function syncAppearance() {
  intelligenceAppearance.send()
  if (!isMarkdownMode.value && menuItem.value?.url) {
    sendWelfareAppearance(embeddedFrame.value, menuItem.value.url, appearance().state, appStore.cachedPublicSettings?.console_corner_radius)
  }
}

function handleEmbedLoad() {
  studioFrameLoaded.value = true
  syncAppearance()
  studioHost.reset()
  studioHost.send()
}

watch(() => appStore.cachedPublicSettings?.console_corner_radius, syncAppearance)
watch([pageTheme, () => locale.value, studioShellMode], () => studioHost.send())
// A different custom page owns a different browsing context. Appearance and
// same-workspace group changes retain the frame, but stale page content cannot flash.
watch(menuItemId, () => { studioFrameLoaded.value = false; studioHost.reset() }, { flush: 'sync' })
// Arm recovery as soon as the iframe exists, even if its document never loads.
watch([embeddedFrame, managedWorkspacePage, embeddedUrl], () => {
  if (managedWorkspacePage.value && embeddedFrame.value) studioHost.send()
  else studioHost.reset()
}, { flush: 'post', immediate: true })
function retryStudioConnection() {
  // Keep the same iframe, draft and session. A retry only repeats the handshake.
  studioHost.send()
}

function generateHeadingId(text: string, index: number): string {
  const base = text
    .toLowerCase()
    .replace(/[^\w一-鿿]+/g, '-')
    .replace(/^-+|-+$/g, '')
  return base ? `${base}-${index}` : `heading-${index}`
}

function isRelativeMarkdownAsset(src: string): boolean {
  const trimmed = src.trim()
  if (!trimmed || /^[a-z][a-z0-9+.-]*:/i.test(trimmed) || trimmed.startsWith('//') || trimmed.startsWith('/')) {
    return false
  }
  const [pathPart] = trimmed.split(/([?#].*)/, 2)
  return pathPart
    .split('/')
    .filter((part) => part && part !== '.')
    .every((part) => part !== '..' && !part.includes('\\'))
}

function buildPageImageUrl(slug: string, src: string): string {
  const trimmed = src.trim()
  const [pathPart, suffix = ''] = trimmed.split(/([?#].*)/, 2)
  const encodedPath = pathPart
    .split('/')
    .filter((part) => part && part !== '.')
    .map((part) => encodeURIComponent(part))
    .join('/')
  return buildApiUrl(`/pages/${encodeURIComponent(slug)}/images/${encodedPath}${suffix}`)
}

async function fetchAndRenderMarkdown(slug: string) {
  const version = ++markdownRequestVersion
  loading.value = true
  tocItems.value = []
  activeHeadingId.value = ''
  try {
    const resp = await fetch(buildApiUrl(`/pages/${encodeURIComponent(slug)}`), {
      headers: authStore.token ? { Authorization: `Bearer ${authStore.token}` } : {},
    })
    if (version !== markdownRequestVersion) return
    if (!resp.ok) {
      renderedHtml.value = `<p class="text-red-500">${t('common.pageNotFound')}</p>`
      return
    }
    let raw = await resp.text()
    if (version !== markdownRequestVersion) return

    raw = raw.replace(
      /!\[([^\]]*)\]\(([^)]+)\)/g,
      (match, alt, src) => isRelativeMarkdownAsset(src) ? `![${alt}](${buildPageImageUrl(slug, src)})` : match
    )

    const html = marked.parse(raw) as string
    const sanitized = DOMPurify.sanitize(html, {
      ADD_TAGS: ['iframe'],
      ADD_ATTR: ['allowfullscreen', 'frameborder', 'src'],
    })

    // Inject IDs into headings and build TOC
    const toc: TocItem[] = []
    let headingIndex = 0
    const withIds = sanitized.replace(
      /<(h[1-4])[^>]*>(.*?)<\/h[1-4]>/gi,
      (_, tag: string, content: string) => {
        const level = parseInt(tag[1])
        const text = content.replace(/<[^>]+>/g, '').trim()
        const id = generateHeadingId(text, headingIndex++)
        toc.push({ id, text, level })
        return `<${tag} id="${id}">${content}</${tag}>`
      }
    )

    renderedHtml.value = withIds
    tocItems.value = toc
  } catch {
    if (version === markdownRequestVersion) {
      renderedHtml.value = '<p class="text-red-500">Failed to load page</p>'
    }
  } finally {
    if (version === markdownRequestVersion) {
      loading.value = false
      await nextTick()
      await nextTick()
      if (version === markdownRequestVersion) injectCopyButtons()
    }
  }
}

function scrollToHeading(id: string) {
  const container = markdownContainer.value
  if (!container) return
  const el = container.querySelector(`#${CSS.escape(id)}`)
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'start' })
    activeHeadingId.value = id
    if (window.innerWidth <= 640) {
      tocVisible.value = false
    }
  }
}

let scrollRafId = 0
function onContentScroll() {
  if (scrollRafId) return
  scrollRafId = requestAnimationFrame(() => {
    scrollRafId = 0
    const container = markdownContainer.value
    if (!container || tocItems.value.length === 0) return

    const containerRect = container.getBoundingClientRect()
    let current = ''

    for (const item of tocItems.value) {
      const el = container.querySelector(`#${CSS.escape(item.id)}`) as HTMLElement | null
      if (el) {
        const elRect = el.getBoundingClientRect()
        if (elRect.top - containerRect.top <= 100) {
          current = item.id
        }
      }
    }
    activeHeadingId.value = current
  })
}

function injectCopyButtons() {
  const container = markdownContainer.value
  if (!container) return

  container.querySelectorAll('pre').forEach((pre) => {
    if (pre.querySelector('.copy-btn')) return
    const btn = document.createElement('button')
    btn.className = 'copy-btn'
    btn.textContent = t('customPage.copyCode')
    btn.addEventListener('click', async () => {
      const code = pre.querySelector('code')?.textContent ?? pre.textContent ?? ''
      try {
        await navigator.clipboard.writeText(code)
        btn.textContent = t('customPage.copiedCode')
        setTimeout(() => { btn.textContent = t('customPage.copyCode') }, 2000)
      } catch {
        btn.textContent = t('customPage.copyCodeFailed')
        setTimeout(() => { btn.textContent = t('customPage.copyCode') }, 2000)
      }
    })
    pre.style.position = 'relative'
    pre.appendChild(btn)
  })
}

watch(markdownSlug, (slug) => {
  if (slug) {
    fetchAndRenderMarkdown(slug)
  } else {
    markdownRequestVersion++
    loading.value = false
    renderedHtml.value = ''
    tocItems.value = []
  }
}, { immediate: true })

onMounted(async () => {
  window.addEventListener('message', handleEmbeddedSessionCheck)
  window.addEventListener('message', intelligenceAppearance.receive)
  window.addEventListener('message', studioHost.receive)
  stopAppearance = appearance().subscribe(syncAppearance)
  pageTheme.value = detectTheme()

  if (typeof document !== 'undefined') {
    themeObserver = new MutationObserver(() => {
      pageTheme.value = detectTheme()
    })
    themeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['class'],
    })
  }

  if (appStore.publicSettingsLoaded) return
  loading.value = true
  try {
    await appStore.fetchPublicSettings()
  } finally {
    loading.value = false
  }
})

onUnmounted(() => {
  window.removeEventListener('message', handleEmbeddedSessionCheck)
  window.removeEventListener('message', intelligenceAppearance.receive)
  window.removeEventListener('message', studioHost.receive)
  studioHost.dispose()
  stopAppearance?.()
  markdownRequestVersion++
  if (themeObserver) {
    themeObserver.disconnect()
    themeObserver = null
  }
})
</script>

<style scoped>
.custom-page-layout {
  @apply flex flex-col;
  height: calc(100vh - 64px - 4rem);
}

/* The member page already has its own responsive gutters and card boundaries. */
:global(.sources-console main:has(> .welfare-page-layout)) { padding: 0; }
.welfare-page-layout { height: calc(100dvh - 65px); }
.welfare-page-layout .custom-embed-shell { border-radius: 0; background: var(--console-page); }
.studio-page-layout { height: 100%; background: var(--console-page); }
.custom-embed-shell.studio-embed-shell { border-radius: 0; background: var(--console-page); }
.studio-loading-state {
  @apply absolute inset-0 z-10 flex flex-col items-center justify-center gap-4 text-sm;
  background: var(--console-page);
  color: var(--console-strong);
}
.studio-loading-mark {
  @apply h-8 w-8 animate-spin rounded-full border-2;
  border-color: var(--console-line);
  border-top-color: var(--console-active-icon);
}
.studio-recovery-bar {
  @apply absolute bottom-4 left-4 right-4 z-20 flex flex-wrap items-center justify-center gap-3 rounded-xl border p-3 text-sm shadow-sm;
  background: var(--console-surface);
  color: var(--console-text);
  border-color: var(--console-line);
}
@media (prefers-reduced-motion: reduce) { .studio-loading-mark { animation: none; } }

.toc-sidebar {
  @apply flex flex-col h-full border-r border-gray-200 dark:border-dark-600 bg-gray-50 dark:bg-dark-800;
  width: min(240px, 30%);
  min-width: 160px;
  max-width: 280px;
  overflow: hidden;
}

@media (max-width: 640px) {
  .toc-sidebar {
    position: absolute;
    left: 0;
    top: 0;
    z-index: 20;
    width: 70%;
    max-width: 240px;
    height: 100%;
    box-shadow: 2px 0 8px rgba(0, 0, 0, 0.1);
  }
}

.toc-header {
  @apply flex items-center justify-between px-4 py-3 border-b border-gray-200 dark:border-dark-600;
}

.toc-title {
  @apply text-sm font-semibold text-gray-700 dark:text-dark-200;
}

.toc-close-btn {
  @apply p-1 rounded text-gray-400 hover:text-gray-600 dark:hover:text-dark-200 hover:bg-gray-200 dark:hover:bg-dark-600 transition-colors;
}

.toc-nav {
  @apply flex-1 overflow-y-auto py-2 px-2;
}

.toc-item {
  @apply block px-2 py-1.5 text-sm rounded transition-colors truncate;
  @apply text-gray-600 dark:text-dark-300 hover:text-gray-900 dark:hover:text-white hover:bg-gray-200 dark:hover:bg-dark-600;
}

.toc-item.toc-active {
  @apply text-primary-600 dark:text-primary-400 bg-primary-50 dark:bg-primary-900/20 font-medium;
}

.toc-level-1 { padding-left: 8px; }
.toc-level-2 { padding-left: 20px; }
.toc-level-3 { padding-left: 32px; }
.toc-level-4 { padding-left: 44px; }

.toc-toggle-btn {
  @apply absolute left-2 top-2 z-10 flex items-center px-2 py-1.5 rounded-md text-sm;
  @apply bg-white dark:bg-dark-700 border border-gray-200 dark:border-dark-500;
  @apply text-gray-600 dark:text-dark-300 hover:bg-gray-100 dark:hover:bg-dark-600;
  @apply shadow-sm transition-colors cursor-pointer;
}

.custom-embed-shell {
  @apply relative;
  @apply h-full w-full overflow-hidden rounded-2xl;
  @apply bg-gradient-to-b from-gray-50 to-white dark:from-dark-900 dark:to-dark-950;
  @apply p-0;
}

.custom-open-fab {
  @apply absolute right-3 top-3 z-10 w-max max-w-full touch-none select-none transition-colors;
  @apply shadow-sm backdrop-blur supports-[backdrop-filter]:bg-white/80 dark:supports-[backdrop-filter]:bg-dark-800/80;
}

.custom-embed-frame {
  display: block;
  margin: 0;
  width: 100%;
  height: 100%;
  border: 0;
  border-radius: 0;
  box-shadow: none;
  background: transparent;
}
</style>

<style>
.markdown-page-content {
  line-height: 1.7;
  color: inherit;
}
.markdown-page-content h1 { @apply text-3xl font-bold mt-8 mb-4 pb-2 border-b border-gray-200 dark:border-dark-600; }
.markdown-page-content h2 { @apply text-2xl font-bold mt-6 mb-3; }
.markdown-page-content h3 { @apply text-xl font-semibold mt-5 mb-2; }
.markdown-page-content h4 { @apply text-lg font-semibold mt-4 mb-2; }
.markdown-page-content p { @apply mb-4; }
.markdown-page-content ul { @apply list-disc pl-6 mb-4; }
.markdown-page-content ol { @apply list-decimal pl-6 mb-4; }
.markdown-page-content li { @apply mb-1; }
.markdown-page-content a { @apply text-primary-500 hover:text-primary-600 underline; }
.markdown-page-content blockquote { @apply border-l-4 border-gray-300 dark:border-dark-500 pl-4 italic text-gray-600 dark:text-dark-300 my-4; }
.markdown-page-content img { @apply max-w-full h-auto rounded-lg my-4; }
.markdown-page-content table { @apply w-full border-collapse my-4; }
.markdown-page-content th { @apply border border-gray-300 dark:border-dark-500 px-3 py-2 bg-gray-50 dark:bg-dark-700 font-semibold text-left; }
.markdown-page-content td { @apply border border-gray-300 dark:border-dark-500 px-3 py-2; }
.markdown-page-content code { @apply bg-gray-100 dark:bg-dark-700 px-1.5 py-0.5 rounded text-sm font-mono; }
.markdown-page-content pre { @apply bg-gray-900 dark:bg-dark-900 text-gray-100 p-4 rounded-lg overflow-x-auto my-4 relative; }
.markdown-page-content pre code { @apply bg-transparent p-0 text-inherit; }
.markdown-page-content hr { @apply my-6 border-gray-200 dark:border-dark-600; }

.copy-btn {
  position: absolute;
  top: 8px;
  right: 8px;
  padding: 4px 10px;
  font-size: 12px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.15);
  color: #e2e8f0;
  border: 1px solid rgba(255, 255, 255, 0.2);
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.2s, background 0.2s;
  font-family: inherit;
}
.copy-btn:hover { background: rgba(255, 255, 255, 0.25); }
pre:hover .copy-btn { opacity: 1; }
</style>
