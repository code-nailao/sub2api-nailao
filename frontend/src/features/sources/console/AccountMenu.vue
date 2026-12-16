<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useEventListener, useResizeObserver } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import { getTooltipPosition } from '@/utils/floatingPanel'
import SidebarThemePicker from '../SidebarThemePicker.vue'
import { useAppearance } from '../useAppearance'

const props = defineProps<{ desktop: boolean }>()
const { t } = useI18n()
const { customizable, isDark } = useAppearance()
const entries = computed(() => [
  { key: 'appearance', label: t('nav.appearance'), icon: isDark.value ? 'moon' : 'sun' },
  { key: 'language', label: t('nav.accountLanguage'), icon: 'globe' },
] as const)
type EntryKey = typeof entries.value[number]['key']
const panelId = useId()
const root = ref<HTMLElement>()
const main = ref<HTMLElement>()
const panel = ref<HTMLElement>()
const active = ref<EntryKey>()
const trigger = ref<HTMLButtonElement>()
const position = ref<{ left: string; top: string }>()
const inline = computed(() => !!active.value && !position.value)
let timer: ReturnType<typeof setTimeout> | undefined

// The short desktop rail scrolls as a whole and would clip a side panel.
function canFloat(bounds: DOMRect, width: number) {
  return props.desktop && window.innerHeight > 540 &&
    Math.max(bounds.left, width - bounds.right) >= bounds.width + 16
}

function reposition() {
  if (!active.value || !root.value || !trigger.value) return
  const bounds = root.value.getBoundingClientRect()
  const width = document.documentElement.clientWidth || window.innerWidth
  if (!canFloat(bounds, width)) {
    position.value = undefined
    return
  }
  const { top, bottom } = trigger.value.getBoundingClientRect()
  const point = getTooltipPosition(
    { top, bottom, left: bounds.left, right: bounds.right },
    { width: bounds.width, height: panel.value?.offsetHeight ?? 0 },
    width, window.innerHeight, 'right',
  )
  position.value = {
    left: point.left - bounds.left - root.value.clientLeft + 'px',
    top: point.top - bounds.top - root.value.clientTop + 'px',
  }
}
useResizeObserver([root, panel], reposition)
useEventListener('resize', reposition)

function cancelHover() {
  clearTimeout(timer)
}

function back() {
  cancelHover()
  if (!active.value) return false
  active.value = undefined
  nextTick(() => focusItem(main.value, trigger.value))
  return true
}
defineExpose({ back, focusAction })

watch(customizable, allowed => {
  if (!allowed && active.value === 'appearance') {
    cancelHover()
    active.value = undefined
    nextTick(() => focusItem(main.value, main.value?.querySelector('[data-entry="language"]')))
  }
})
onBeforeUnmount(cancelHover)

async function open(key: EntryKey, button: HTMLButtonElement, focus: boolean) {
  cancelHover()
  if (key === 'appearance' && !customizable.value) return
  if (!focus && panel.value?.contains(document.activeElement)) button.focus({ preventScroll: true })
  trigger.value = button
  active.value = key
  // Choose the layout before rendering. A transient inert main menu would drop focus.
  reposition()
  if (!focus && !position.value) {
    active.value = undefined
    return
  }
  await nextTick()
  reposition()
  if (focus) {
    focusItem(panel.value, panel.value?.querySelector<HTMLElement>('input:checked, button[aria-pressed="true"]'))
  }
}

function hover(key: EntryKey, event: PointerEvent) {
  cancelHover()
  if (event.pointerType === 'touch' || !props.desktop || active.value === key) return
  const button = event.currentTarget as HTMLButtonElement
  timer = setTimeout(() => open(key, button, false), active.value ? 200 : 120)
}

function leave(event: PointerEvent) {
  cancelHover()
  if (inline.value || event.pointerType === 'touch' || !active.value) return
  timer = setTimeout(() => {
    if (panel.value?.contains(document.activeElement)) back()
    else active.value = undefined
  }, 240)
}

// Scroll just the list, even in a short drawer with its own scroll container.
function focusItem(list?: HTMLElement, item?: HTMLElement | null) {
  if (!list || !item) return
  item.focus({ preventScroll: true })
  const bounds = list.getBoundingClientRect()
  const row = (item.closest('label') ?? item).getBoundingClientRect()
  const top = bounds.top + (item.closest('.account-back') ? 0 : list.querySelector<HTMLElement>('.account-back')?.offsetHeight ?? 0)
  if (row.top < top) list.scrollTop -= top - row.top
  else if (row.bottom > bounds.bottom) list.scrollTop += row.bottom - bounds.bottom
}

function focusAction(last: boolean) {
  const items = main.value?.querySelectorAll<HTMLElement>('.dropdown-item')
  if (items) focusItem(main.value, items[last ? items.length - 1 : 0])
}

function navigate(event: KeyboardEvent) {
  if (event.key === 'ArrowLeft' && active.value) {
    // The swatch grid keeps native horizontal radio navigation.
    if ((event.target as HTMLElement).matches('[name="account-palette"]')) return
    event.preventDefault()
    back()
    return
  }
  if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return
  cancelHover()
  if (event.target instanceof HTMLInputElement) return
  const group = panel.value?.contains(event.target as Node) ? panel.value : main.value
  const items = Array.from(group?.querySelectorAll<HTMLElement>('a, button:not(:disabled), input:checked') ?? [])
  if (!items.length) return
  event.preventDefault()
  const index = items.indexOf(event.target as HTMLElement)
  const step = event.key === 'ArrowDown' ? 1 : -1
  focusItem(group, items[(index + step + items.length) % items.length])
}
</script>

<template>
  <div ref="root" class="account-popover dropdown w-64 max-w-[calc(100vw-1.5rem)]" @keydown="navigate">
    <!-- Keep the main panel's dimensions and scroll position when showing the mobile page. -->
    <div ref="main" class="account-main" :class="{ invisible: inline }" :inert="inline || undefined" @scroll="reposition">
      <slot />
      <div class="border-t border-gray-100 py-1 dark:border-dark-700">
        <template v-for="item in entries" :key="item.key">
          <button
            v-if="item.key !== 'appearance' || customizable"
            type="button"
            class="dropdown-item w-full"
            :data-entry="item.key"
            :aria-expanded="active === item.key"
            :aria-controls="active === item.key ? panelId : undefined"
            @pointerenter="hover(item.key, $event)"
            @pointerleave="leave"
            @click="open(item.key, $event.currentTarget as HTMLButtonElement, true)"
            @keydown.right.prevent="open(item.key, $event.currentTarget as HTMLButtonElement, true)"
          >
            <Icon :name="item.icon" size="sm" aria-hidden="true" />
            {{ item.label }}
            <Icon name="chevronRight" size="sm" class="ml-auto shrink-0" aria-hidden="true" />
          </button>
        </template>
      </div>
      <slot name="footer" />
    </div>
    <div
      v-if="active"
      :id="panelId"
      ref="panel"
      role="group"
      :aria-label="t(active === 'appearance' ? 'nav.appearance' : 'nav.language')"
      class="account-submenu"
      :class="inline ? 'absolute inset-0' : 'dropdown w-full'"
      :style="position"
      @pointerenter="cancelHover"
      @focusin="cancelHover"
      @pointerleave="leave"
    >
      <div v-if="inline" class="account-back sticky top-0 z-10 border-b px-1 py-1">
        <button type="button" class="dropdown-item w-full" @click="back">
          <Icon name="chevronLeft" size="sm" aria-hidden="true" />
          {{ t('common.back') }}
          <span class="ml-auto text-xs">{{ t(active === 'appearance' ? 'nav.appearance' : 'nav.language') }}</span>
        </button>
      </div>
      <SidebarThemePicker v-if="active === 'appearance'" />
      <!-- Reuse the shared switcher, including its locale loading and page refresh. -->
      <LocaleSwitcher v-else inline class="account-language" />
    </div>
  </div>
</template>

<style scoped>
.account-popover, .account-submenu {
  padding: 0;
  overflow-wrap: anywhere;
  animation: none;
}
.account-main, .account-submenu {
  max-height: inherit;
  overflow-y: auto;
  overscroll-behavior: contain;
  border-radius: inherit;
}
.account-submenu.dropdown { max-height: calc(100dvh - 16px); }
.account-back { background: var(--console-surface); border-color: var(--console-line); }
.account-main :deep(.border-t), .account-main :deep(.border-b) { border-color: var(--console-line); }
.account-main :deep(.dropdown-item), .account-back .dropdown-item {
  margin-inline: 4px;
  width: calc(100% - 8px);
  padding-inline: 12px;
  border-radius: var(--console-radius-control);
}
.account-main :deep(.dropdown-item[aria-expanded="true"]) { background: var(--console-hover); }
.account-language { border: 0; padding: 4px; }
.account-language :deep(> span) { display: none; }
.account-language :deep([role="group"]) {
  width: 100%;
  flex-direction: column;
  padding: 0;
  background: transparent;
}
.account-language :deep(button) {
  display: flex;
  align-items: center;
  padding: 8px 12px;
  color: var(--console-text);
  border-radius: var(--console-radius-control);
  background: transparent;
  box-shadow: none;
  font-size: 14px;
}
.account-language :deep(button:hover) { background: var(--console-hover); }
.account-language :deep([aria-pressed="true"]::after) {
  content: '';
  margin-inline: auto 4px;
  width: 6px;
  height: 11px;
  border: solid currentColor;
  border-width: 0 2px 2px 0;
  transform: rotate(45deg);
}
@media (max-width: 1023px) {
  .account-main :deep(.dropdown-item), .account-back .dropdown-item, .account-language :deep(button) { min-height: 40px; }
}
@media (prefers-reduced-motion: no-preference) {
  .account-submenu.dropdown { animation: reveal 120ms ease-out; }
  @keyframes reveal { from { opacity: 0; } }
}
@media (prefers-reduced-motion: reduce) {
  .account-main :deep(.dropdown-item), .account-back .dropdown-item { transition: none; }
}
</style>
