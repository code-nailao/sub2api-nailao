<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, shallowRef, useId, watch } from 'vue'
import { useEventListener } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { sanitizeSvg } from '@/utils/sanitize'
import { appearanceModes, useAppearance } from '../useAppearance'
import { isNavigationActive } from './navigation'

type Page = { path: string; label: string; parentLabel?: string; icon: unknown; iconSvg?: string }
type Result = { label: string; page: Page } | { label: string; appearance: typeof appearanceModes[number] }
const props = defineProps<{ sections: { name: string; items: Page[] }[]; collapsed: boolean }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const { t } = useI18n()
const route = useRoute()
const { mode, setMode, customizable } = useAppearance()
const modifier = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl'
const dialog = ref<HTMLDialogElement>()
const input = ref<HTMLInputElement>()
const listId = useId()
const list = ref<HTMLElement>()
const open = ref(false)
const leaving = shallowRef<Animation>()
const query = ref('')
const selected = ref(0)

// Extra search terms never introduce destinations or inspect page contents.
const aliases: Record<string, string> = {
  '/dashboard': '首页 概览 overview',
  '/usage': '用量 消费 日志 logs cost',
  '/keys': '密钥 api key apikey',
  '/orders': '订单 支付记录 账单 余额 流水 收支 赠送 扣费 退款 payment billing balance history',
  '/admin/connections': '请求耗时 连接诊断 零输出 首字 延迟 请求 ID timing latency trace zero output',
  '/invoices': '我的发票 申请开票 开票记录 发票抬头 invoice billing profile',
  '/admin/orders/invoices': '发票管理 开票审核 历史入账补录 登记充值 充值登记 invoice register credit',
  '/tickets': '我的工单 新建工单 客服 支持 support help',
  '/admin/tickets': '工单收件箱 工单管理 客服 支持 support inbox',
  '/purchase': '充值 余额 topup recharge',
  '/model-plaza': '模型 价格 models pricing',
  '/profile': '设置 个人资料 settings account',
}
const modeAliases = { light: '浅色 亮色', dark: '深色 暗色 夜间', system: '系统 自动' }
const groups = computed(() => {
  const term = query.value.trim().toLowerCase()
  const matches = (...fields: string[]) => fields.some(field => field.toLowerCase().includes(term))
  const pages = props.sections.map(section => ({
    label: t(`nav.sections.${section.name}`),
    items: section.items.filter(item => {
      const path = item.path.split('?')[0]
      return matches(item.label, item.parentLabel ?? '', path, aliases[path] ?? '')
    }).map(page => ({ page, label: page.label })),
  }))
  const appearance = {
    label: t('nav.appearance'),
    items: (customizable?.value === false ? [] : appearanceModes).filter(option => matches(t(option.label), option.key, modeAliases[option.key], t('nav.appearance'), '主题 theme'))
      .map(option => ({ appearance: option, label: t(option.label) })),
  }
  let index = 0
  return [...pages, appearance].filter(group => group.items.length).map(group => ({
    label: group.label,
    items: group.items.map((result: Result) => ({ result, index: index++ })),
  }))
})
const results = computed(() => groups.value.flatMap(group => group.items))
watch(results, () => {
  selected.value = 0
  if (list.value) list.value.scrollTop = 0
})

let position: { left: number; top: number } | undefined

function restorePosition() {
  if (position && (window.scrollX !== position.left || window.scrollY !== position.top)) {
    window.scrollTo({ ...position, behavior: 'instant' })
  }
}

function clearPosition() {
  if (!position) return
  position = undefined
  document.body.style.removeProperty('--console-search-padding')
}
onBeforeUnmount(clearPosition)

function lockPosition() {
  // Measure before [open] hides the scrollbar. Custom scrollbars don't always
  // retain their gutter with overflow: hidden, even with scrollbar-gutter: stable.
  const { clientWidth } = document.documentElement
  const gutter = clientWidth ? Math.max(0, window.innerWidth - clientWidth) : 0
  const padding = parseFloat(getComputedStyle(document.body).paddingInlineEnd) || 0
  document.body.style.setProperty('--console-search-padding', `${padding + gutter}px`)
  position = { left: window.scrollX, top: window.scrollY }
}

function show() {
  const el = dialog.value
  if (!el || (el.open && !leaving.value)) return
  // Reverse an exit in place, keeping the original focus target and scrollbar gutter.
  leaving.value = undefined
  if (!el.open) lockPosition()
  query.value = ''
  selected.value = 0
  if (list.value) list.value.scrollTop = 0
  open.value = true
  if (!el.open) el.showModal()
  input.value?.focus({ preventScroll: true })
  el.classList.add('is-visible')
  restorePosition()
}

function onClose() {
  // A native close event can arrive after a quick reopen.
  if (dialog.value?.open) return
  dialog.value?.classList.remove('is-visible')
  leaving.value = undefined
  open.value = false
  restorePosition()
  clearPosition()
}

async function dismiss(result?: Result) {
  const el = dialog.value
  if (!el?.open || leaving.value) return
  // Keep [open], the result list and the native focus trap until the fade ends.
  // Reduced motion produces no transition, so close synchronously in that case.
  el.classList.remove('is-visible')
  const fade = el.getAnimations?.().find(a => 'transitionProperty' in a && a.transitionProperty === 'opacity')
  if (fade) {
    leaving.value = fade
    // Reversing the transition or changing motion preferences cancels it.
    await fade.finished.catch(() => {})
    if (leaving.value !== fade || dialog.value !== el || !el.open) return
  }
  el.close()
  // Finish restoring the old page before the router takes over scrolling.
  onClose()
  if (!result) return
  if ('page' in result) emit('navigate', result.page.path)
  else setMode(result.appearance.key)
}

function revealSelection() {
  const container = list.value
  const option = container?.querySelector('[aria-selected="true"]')
  if (!container || !option) return
  // scrollIntoView can also scroll the sidebar or the document.
  const bounds = container.getBoundingClientRect()
  const item = option.getBoundingClientRect()
  if (item.top < bounds.top) container.scrollTop += item.top - bounds.top
  else if (item.bottom > bounds.bottom) container.scrollTop += item.bottom - bounds.bottom
}

function onKeydown(event: KeyboardEvent) {
  if (leaving.value || event.isComposing || event.keyCode === 229 || !results.value.length) return
  if (event.key === 'Enter') {
    event.preventDefault()
    void dismiss(results.value[selected.value].result)
  } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    const count = results.value.length
    selected.value = (selected.value + (event.key === 'ArrowDown' ? 1 : -1) + count) % count
    void nextTick(revealSelection)
  }
}

useEventListener(window, 'keydown', event => {
  if (event.defaultPrevented || event.isComposing || event.keyCode === 229 || event.altKey || event.shiftKey ||
      !(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 'k') return
  const visible = dialog.value?.open
  if (!visible && document.querySelector('[aria-modal="true"], dialog[open]')) return
  event.preventDefault()
  if (event.repeat) return
  if (visible && !leaving.value) void dismiss()
  else show()
})
</script>

<template>
  <button type="button" class="console-search" :class="{ compact: collapsed }" :aria-label="t('nav.searchMenu')"
    :title="collapsed ? t('nav.searchMenu') : undefined" aria-haspopup="dialog" :aria-expanded="open"
    aria-keyshortcuts="Meta+k Control+k" @click="show">
    <Icon name="search" size="md" :stroke-width="1.8" />
    <template v-if="!collapsed">
      {{ t('common.search') }}…
      <span class="ml-auto hidden gap-0.5 lg:flex" aria-hidden="true"><kbd>{{ modifier }}</kbd><kbd>K</kbd></span>
    </template>
  </button>

  <dialog ref="dialog" class="nav-search" :aria-label="t('nav.searchMenu')"
    @close="onClose" @cancel.prevent="dismiss()" @click.self="dismiss()">
    <!-- Let showModal focus the panel first so only our preventScroll call focuses the input. -->
    <div class="search-panel" tabindex="-1" autofocus>
      <div class="search-field">
        <Icon name="search" class="shrink-0" />
        <input ref="input" v-model="query" type="text" autocomplete="off" spellcheck="false" :readonly="!!leaving"
          role="combobox" aria-autocomplete="list" :aria-expanded="open" :aria-label="t('nav.searchMenu')"
          :aria-controls="listId" :aria-activedescendant="results.length ? `${listId}-${selected}` : undefined"
          :placeholder="t('nav.searchHint')" @keydown="onKeydown" />
        <button type="button" class="search-close" :aria-label="t('common.close')" @click="dismiss()">
          <kbd class="hidden sm:block">Esc</kbd><Icon name="x" class="sm:hidden" />
        </button>
      </div>
      <div v-if="open" ref="list" :id="listId" role="listbox" :aria-label="t('nav.searchMenu')" class="search-results">
        <div v-for="group in groups" :key="group.label" role="group" :aria-label="group.label">
          <div class="group-title" aria-hidden="true">{{ group.label }}</div>
          <button v-for="{ result, index } in group.items" :key="'page' in result ? result.page.path : result.appearance.key"
            :id="`${listId}-${index}`" type="button" tabindex="-1" role="option" :aria-selected="index === selected"
            @pointermove="selected = index" @mousedown.prevent @click="dismiss(result)">
            <template v-if="'page' in result">
              <span v-if="result.page.iconSvg" class="custom-icon" v-html="sanitizeSvg(result.page.iconSvg)"></span>
              <component v-else-if="result.page.icon" :is="result.page.icon" class="h-5 w-5" />
              <Icon v-else name="link" />
            </template>
            <Icon v-else :name="result.appearance.icon" />
            <span class="truncate">{{ result.label }}</span>
            <span v-if="'page' in result && isNavigationActive(route.path, result.page.path)" class="current">{{ t('nav.currentPage') }}</span>
            <span v-else-if="'appearance' in result && result.appearance.key === mode" class="current">{{ t('nav.currentMode') }}</span>
            <span v-if="selected === index" class="ml-auto" aria-hidden="true">↵</span>
          </button>
        </div>
        <p v-if="!groups.length" role="status" class="py-10 text-center text-sm">{{ t('nav.noMatches') }}</p>
      </div>
      <div class="search-keys" aria-hidden="true">
        <kbd>↑</kbd><kbd>↓</kbd>{{ t('nav.searchSelect') }}<kbd class="ml-3">↵</kbd>{{ t('nav.searchOpen') }}
      </div>
    </div>
  </dialog>
</template>

<style scoped>
.console-search, .search-field, .search-results button, .search-keys { display: flex; align-items: center; gap: 12px; }
.console-search {
  width: 100%; height: var(--su-control-height); padding: 0 10px; font-size: 14px; font-weight: 500; line-height: 20px;
  border: 1px solid var(--console-line); border-radius: var(--console-radius-control); color: var(--console-text);
}
.console-search:hover, .search-close:hover { background: var(--console-hover); }
.console-search.compact { height: 40px; justify-content: center; border-color: transparent; }
kbd {
  min-width: 20px; padding: 0 4px; line-height: 18px; font-family: inherit; font-size: 12px; text-align: center;
  color: var(--console-muted); border: 1px solid color-mix(in srgb, var(--console-line) 90%, currentColor); border-radius: var(--console-radius-inner);
}
:global(html:has(.nav-search[open])) { scroll-behavior: auto; }
:global(body:has(.nav-search[open])) {
  overflow: hidden;
  padding-inline-end: var(--console-search-padding);
}
.nav-search {
  width: min(560px, calc(100vw - 28px)); margin: min(15dvh, 144px) auto auto; padding: 0;
  color: var(--console-muted); background: var(--console-surface); border: 1px solid var(--console-line);
  border-radius: var(--console-radius-card); box-shadow: 0 18px 64px rgb(0 0 0 / .18); overflow: hidden;
}
.nav-search::backdrop { background: rgb(16 16 20 / .32); backdrop-filter: blur(3px); }
.nav-search:not(.is-visible) .search-panel { pointer-events: none; }
@media (prefers-reduced-motion: no-preference) {
  .nav-search, .nav-search::backdrop { transition: opacity 120ms ease-in; }
  .nav-search { transition-property: opacity, transform; }
  .nav-search:not(.is-visible), .nav-search:not(.is-visible)::backdrop { opacity: 0; }
  .nav-search:not(.is-visible) { transform: translateY(-6px); }
  .nav-search.is-visible, .nav-search.is-visible::backdrop {
    transition-duration: 180ms;
    transition-timing-function: cubic-bezier(.2, .8, .2, 1);
  }
}
.search-panel { display: flex; flex-direction: column; max-height: min(584px, 76dvh); }
.search-field { padding: 14px 18px; border-bottom: 1px solid var(--console-line); }
.nav-search .search-field input { flex: 1; min-width: 0; color: var(--console-strong); background: transparent; font-size: 16px; outline: none; }
.search-field input::placeholder { color: var(--console-muted); }
.search-close { padding: 4px; border-radius: var(--console-radius-control); }
.search-results { overflow-y: auto; overscroll-behavior: contain; padding: 6px 8px 8px; }
.search-results > div + div { border-top: 1px solid var(--console-line); margin-top: 6px; }
.group-title { padding: 10px 12px 5px; font-size: 12px; font-weight: 500; }
.search-results button { width: 100%; min-height: 40px; padding: 8px 12px; border-radius: var(--console-radius-control); text-align: left; font-size: 14px; color: var(--console-text); }
.search-results button[aria-selected="true"] { background: var(--console-selected); color: var(--console-strong); }
.search-results button[aria-selected="true"] > :first-child { color: var(--console-active-icon); }
.custom-icon :deep(svg) { width: 20px; height: 20px; }
.search-results button > :not(.truncate) { flex-shrink: 0; }
.current { font-size: 12px; color: var(--console-muted); }
.search-keys { padding: 10px 20px; gap: 5px; font-size: 12px; border-top: 1px solid var(--console-line); }
@media (max-width: 639px) {
  .nav-search { margin-top: 12px; }
  .search-panel { max-height: calc(100dvh - 26px); }
  .search-results button { min-height: 44px; }
  .search-keys { display: none; }
}
</style>
