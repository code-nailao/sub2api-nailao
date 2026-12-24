<template>
  <div
    ref="bar"
    class="scrollbar-hide mb-4 flex h-13 min-w-0 shrink-0 items-center overflow-x-auto whitespace-nowrap rounded-lg bg-primary-50 text-xs font-medium text-primary-700 dark:bg-primary-900/20 dark:text-primary-300 [&>button]:h-7 [&>button]:shrink-0"
    :class="narrow ? 'gap-1 px-1.5' : 'gap-3 px-3'"
  >
    <span
      role="status"
      class="shrink-0 tabular-nums text-primary-900 dark:text-primary-100"
      :class="{ 'text-sm': !narrow, 'sr-only': compactCount || (narrow && !count && canSelectAll) }"
    >
      {{ summary }}
    </span>
    <span v-if="compactCount" aria-hidden="true" :title="summary" class="tabular-nums">{{ count }}</span>
    <button
      v-if="count"
      type="button"
      class="hover:underline"
      :aria-label="t('admin.accounts.bulkActions.clear')"
      :title="t('admin.accounts.bulkActions.clear')"
      @click="$emit('clear')"
    >
      <Icon v-if="narrow" name="x" size="sm" class="mx-1" />
      <template v-else>{{ t('admin.accounts.bulkActions.clear') }}</template>
    </button>
    <template v-if="!collapsed">
      <button
        v-for="action in selectionActions"
        :key="action.label"
        type="button"
        class="hover:underline disabled:cursor-not-allowed disabled:opacity-60"
        :disabled="action.disabled"
        @click="action.run()"
      >
        {{ action.label }}
      </button>
    </template>
    <button
      v-if="count"
      type="button"
      class="btn btn-primary btn-sm ml-auto"
      :class="{ 'px-1.5': narrow }"
      :aria-label="t('admin.accounts.bulkActions.editSelected')"
      :title="t('admin.accounts.bulkActions.editSelected')"
      @click="$emit('edit-selected')"
    >
      <Icon v-if="compactEdit" name="edit" size="sm" aria-hidden="true" />
      <template v-else>{{ t('admin.accounts.bulkActions.editSelected') }}</template>
    </button>
    <button
      v-if="count && probeEligible"
      type="button"
      class="btn btn-secondary btn-sm"
      :class="{ 'px-1.5': narrow }"
      :disabled="selectingAll"
      @click="$emit('probe-plans')"
    >
      {{ t('admin.accounts.quality.batch') }}
    </button>
    <button
      v-if="!collapsed"
      type="button"
      class="btn btn-sm"
      :class="count ? 'btn-secondary' : 'btn-primary ml-auto'"
      @click="$emit('edit-filtered')"
    >
      {{ filteredLabel }}
    </button>
    <button
      v-if="count"
      ref="trigger"
      type="button"
      class="btn btn-secondary btn-sm px-2"
      aria-haspopup="menu"
      :aria-expanded="open"
      :aria-label="t('admin.accounts.moreActions')"
      :title="t('admin.accounts.moreActions')"
      @click="open ? closeMenu() : openMenu()"
      @keydown.down.prevent="openMenu()"
      @keydown.up.prevent="openMenu(true)"
    >
      <Icon name="more" size="sm" />
      <span v-if="!narrow">{{ t('admin.accounts.moreActions') }}</span>
    </button>
    <Teleport to="body">
      <div
        v-if="open && count"
        ref="menu"
        role="menu"
        :aria-label="t('admin.accounts.moreActions')"
        class="fixed z-[9999] overflow-y-auto overscroll-contain rounded-xl border border-gray-200 bg-white p-1 text-sm text-gray-800 shadow-lg dark:border-dark-600 dark:bg-dark-800 dark:text-gray-100"
        :style="menuStyle"
        @keydown.esc.stop.prevent="closeMenu"
        @keydown.tab="closeMenu"
        @keydown.down.prevent="focusItem(1)"
        @keydown.up.prevent="focusItem(-1)"
      >
        <button
          v-for="action in menuActions"
          :key="action.label"
          type="button"
          role="menuitem"
          tabindex="-1"
          :disabled="action.disabled"
          class="block w-full rounded-lg px-3 py-2 text-left hover:bg-gray-100 focus-visible:bg-gray-100 disabled:opacity-60 dark:hover:bg-dark-700 dark:focus-visible:bg-dark-700"
          :class="{ 'text-red-600 dark:text-red-400': action.danger, 'border-t': action.divider }"
          @click="closeMenu(); action.run()"
        >
          {{ action.label }}
        </button>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { onClickOutside, useElementBounding, useElementSize, useWindowSize } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { getFloatingPanelPosition } from '@/utils/floatingPanel'

const props = defineProps<{
  selectedIds: number[]
  probeEligible: boolean
  totalResults: number
  selectingAll: boolean
  allResultsSelected: boolean
}>()

const emit = defineEmits([
  'menu-change',
  'delete',
  'edit-selected',
  'edit-filtered',
  'clear',
  'select-page',
  'select-all-results',
  'toggle-schedulable',
  'reset-status',
  'refresh-token',
  'probe-upstream-billing',
  'probe-plans'
])

const { t, locale } = useI18n()
const bar = ref<HTMLElement>()
const { width } = useElementSize(bar, undefined, { box: 'border-box' })
const count = computed(() => props.selectedIds.length)
const canSelectAll = computed(() => !props.allResultsSelected && props.totalResults > count.value)
const narrow = computed(() => width.value < (count.value && locale.value === 'en' ? 768 : 576))
const compactEdit = computed(() => width.value < (locale.value === 'en' ? 448 : 336))
const compactCount = computed(() => count.value > 0 && width.value < (locale.value === 'en' ? 368 : 288))
const collapsed = computed(() => count.value > 0 && width.value < (locale.value === 'en' ? 1024 : 928))
const filteredLabel = computed(() => t('admin.accounts.bulkActions.editFiltered'))
const summary = computed(() => {
  if (!count.value) return t('admin.accounts.bulkEdit.title')
  if (props.allResultsSelected) {
    return narrow.value
      ? t('admin.accounts.bulkActions.selectedAllShort', { count: count.value })
      : t('admin.accounts.bulkActions.selectedAll', { count: count.value })
  }
  return narrow.value || (locale.value === 'en' && !collapsed.value && width.value < 1152)
    ? t('admin.accounts.selectedCount', { count: count.value })
    : t('admin.accounts.bulkActions.selected', { count: count.value })
})

interface Action {
  label: string
  run: () => void
  disabled?: boolean
  divider?: boolean
  danger?: boolean
}

const selectionActions = computed(() => {
  const actions: Action[] = []
  if (count.value) {
    actions.push({ label: t('admin.accounts.bulkActions.selectCurrentPage'), run: () => emit('select-page') })
  }
  if (canSelectAll.value) {
    actions.push({
      label: props.selectingAll
        ? t('admin.accounts.bulkActions.selectingAll')
        : t('admin.accounts.bulkActions.selectAllResults', { count: props.totalResults }),
      disabled: props.selectingAll,
      run: () => emit('select-all-results')
    })
  }
  return actions
})

const menuActions = computed<Action[]>(() => [
  ...(collapsed.value ? selectionActions.value : []),
  { label: t('admin.accounts.bulkActions.resetStatus'), run: () => emit('reset-status'), divider: collapsed.value },
  { label: t('admin.accounts.bulkActions.refreshToken'), run: () => emit('refresh-token') },
  { label: t('admin.accounts.bulkActions.probeUpstreamBilling'), run: () => emit('probe-upstream-billing') },
  { label: t('admin.accounts.bulkActions.enableScheduling'), run: () => emit('toggle-schedulable', true) },
  { label: t('admin.accounts.bulkActions.disableScheduling'), run: () => emit('toggle-schedulable', false) },
  { label: t('admin.accounts.bulkActions.delete'), run: () => emit('delete'), danger: true },
  ...(collapsed.value ? [{ label: filteredLabel.value, run: () => emit('edit-filtered'), divider: true }] : [])
])

const open = ref(false)
const trigger = ref<HTMLButtonElement>()
const menu = ref<HTMLElement>()
const anchor = reactive(useElementBounding(trigger))
const viewport = useWindowSize()
const menuStyle = computed(() => {
  const panel = getFloatingPanelPosition(anchor, viewport.width.value, viewport.height.value, {
    maxWidth: 224, mobileBreakpoint: 0, gap: 6, viewportPadding: 12
  })
  return {
    top: panel.top === null ? 'auto' : `${panel.top}px`,
    bottom: panel.bottom === null ? 'auto' : `${panel.bottom}px`,
    left: `${panel.left}px`,
    width: `${panel.width}px`,
    maxHeight: `${panel.maxHeight}px`
  }
})

function focusItem(step: number) {
  const items = Array.from(menu.value?.querySelectorAll<HTMLButtonElement>('button:enabled') ?? [])
  if (step < 0) items.reverse()
  const current = items.findIndex(item => item === document.activeElement)
  const next = items[current + 1] ?? items[0]
  next?.focus()
}

async function openMenu(last = false) {
  anchor.update()
  open.value = true
  await nextTick()
  focusItem(last ? -1 : 1)
}

function closeMenu() {
  open.value = false
  trigger.value?.focus({ preventScroll: true })
}

onClickOutside(menu, () => { open.value = false }, { ignore: [trigger] })
watch(count, () => { open.value = false })
watch(open, visible => emit('menu-change', visible))
</script>
