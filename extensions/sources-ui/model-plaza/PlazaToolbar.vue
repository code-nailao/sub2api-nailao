<template>
  <div class="flex flex-wrap items-center gap-x-2 gap-y-3 rounded-2xl border border-gray-200/70 bg-white p-4 shadow-sm dark:border-dark-700/60 dark:bg-dark-800/50 md:block md:space-y-4">
    <!-- 平台：一条胶囊轨道，选中项用主色浅底 + 描边，计数放在右侧 -->
    <div class="flex w-full flex-wrap items-center gap-1 rounded-2xl bg-gray-50/90 p-1.5 ring-1 ring-inset ring-gray-200/60 dark:bg-dark-900/40 dark:ring-dark-700/60">
      <button
        type="button"
        class="segment"
        :class="pillClass(platform === 'all')"
        :aria-pressed="platform === 'all'"
        @click="$emit('update:platform', 'all')"
      >
        {{ t('modelPlaza.filters.all') }}
        <span class="count" :class="{ 'count-active': platform === 'all' }">{{ totalModels }}</span>
      </button>
      <button
        v-for="item in platforms"
        :key="item.platform"
        type="button"
        class="segment"
        :class="pillClass(platform === item.platform)"
        :aria-pressed="platform === item.platform"
        @click="$emit('update:platform', item.platform)"
      >
        <span
          v-if="item.platform === CN_SEGMENT"
          class="flex h-4 w-4 items-center justify-center text-gray-500 dark:text-dark-300"
        >
          <svg class="h-4 w-4" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M20 7l-8-4-8 4m16 0l-8 4m8-4v10l-8 4m0-10L4 7m8 4v10M4 7v10l8 4" />
          </svg>
        </span>
        <PlazaPlatformIcon v-else :platform="item.platform" />
        {{ platformLabel(item.platform) }}
        <span class="count" :class="{ 'count-active': platform === item.platform }">{{ item.count }}</span>
      </button>
    </div>

    <!-- 分组倍率：价格的计算口径，默认「全部 · 最低价」 -->
    <div class="flex w-full items-start gap-2">
      <span class="shrink-0 pt-1.5 text-[11px] font-semibold uppercase tracking-wider text-gray-400 dark:text-dark-500">
        {{ t('modelPlaza.filters.groupLabel') }}
      </span>
      <div ref="groupRowRef" class="relative min-w-0 flex-1">
        <div :id="groupOptionsId" data-group-options class="flex flex-wrap items-center gap-1.5">
          <button data-group-all type="button" class="pill order-first" :class="pillClass(groupId === 'all')" :aria-pressed="groupId === 'all'" @click="$emit('update:groupId', 'all')">
            {{ t('modelPlaza.filters.all') }}
            <span class="text-[11px] font-normal opacity-70">{{ t('modelPlaza.filters.lowestSuffix') }}</span>
          </button>
          <button
            v-for="group in visibleGroups"
            :key="group.id"
            type="button"
            class="pill max-w-[min(16rem,100%)]"
            :data-group-choice="group.id"
            :class="pillClass(groupId === group.id)"
            :aria-pressed="groupId === group.id"
            @click="$emit('update:groupId', group.id)"
          >
            <span class="min-w-0 truncate">{{ group.name }}</span>
            <span class="font-mono text-[11px] opacity-75">{{ effectiveRate(group) }}x</span>
          </button>
          <button
            v-if="groupLayout?.canCollapse"
            data-row-toggle
            :class="{ '-order-1': !groupsExpanded && groupLayout?.controlBeforeGroups }"
            :aria-expanded="groupsExpanded"
            :aria-controls="groupOptionsId"
            type="button"
            class="rounded-xl px-3 py-1.5 text-[13px] font-medium text-gray-500 transition hover:bg-gray-50 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-700/60 dark:hover:text-white"
            @click="toggleGroups"
          >
            {{ groupsExpanded ? t('modelPlaza.toolbar.collapseGroups') : t('modelPlaza.toolbar.moreGroups', { count: hiddenGroupCount }) }}
          </button>
        </div>
        <div
          ref="groupMeasureRef"
          :data-selected-id="groupId"
          aria-hidden="true" inert
          class="pointer-events-none invisible absolute inset-x-0 top-0 flex h-0 flex-wrap items-center gap-1.5 overflow-hidden"
        >
          <span data-row-leading class="pill">
            {{ t('modelPlaza.filters.all') }}
            <span class="text-[11px] font-normal opacity-70">{{ t('modelPlaza.filters.lowestSuffix') }}</span>
          </span>
          <span v-for="item in filteredGroups" :key="item.id" :data-row-id="item.id" class="pill max-w-[min(16rem,100%)]">
            <span class="min-w-0 truncate">{{ item.name }}</span>
            <span class="font-mono text-[11px] opacity-75">{{ effectiveRate(item) }}x</span>
          </span>
          <span data-row-more class="absolute left-0 top-0 w-max rounded-xl px-3 py-1.5 text-[13px] font-medium"></span>
        </div>
      </div>
    </div>

    <!-- 搜索、计数与导出（导出做成低存在感的图标，不影响主视觉） -->
    <!-- Flatten the controls on phones to bring the same search field above the filters. -->
    <div class="contents flex-wrap items-center justify-between gap-3 md:flex">
      <p class="mr-auto text-xs text-gray-400 dark:text-dark-500 md:mr-0">
        {{ t('modelPlaza.toolbar.summary', { models: modelCount, groups: groups.length }) }}
      </p>
      <RecommendedGroupScope
        class="max-md:contents"
        :model-value="scope"
        :available="recommendationAvailable"
        :label="recommendationLabel"
        :all-label="t('keys.groupScope.all')"
        :aria-label="t('keys.groupScope.aria')"
        @update:model-value="$emit('update:scope', $event)"
      >
        <template #footer-controls>
          <div class="contents min-w-0 max-w-full flex-wrap items-center justify-end gap-x-3 gap-y-2 md:flex">
            <div class="relative order-first w-full max-w-full md:order-none md:w-64">
              <svg class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-gray-400 dark:text-dark-500" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
                <circle cx="11" cy="11" r="6.5" /><path stroke-linecap="round" d="m16 16 4 4" />
              </svg>
              <input
                :value="search"
                type="text"
                :placeholder="t('modelPlaza.filters.searchPlaceholder')"
                :aria-label="t('modelPlaza.filters.searchPlaceholder')"
                enterkeyhint="search"
                class="input min-h-11 w-full rounded-full py-1.5 pl-9 pr-11 text-base md:min-h-0 md:pr-9 md:text-[13px]"
                @input="$emit('update:search', ($event.target as HTMLInputElement).value)"
              />
              <button
                v-if="search"
                type="button"
                class="absolute right-0 top-1/2 flex h-11 w-11 -translate-y-1/2 items-center justify-center text-gray-400 transition-colors hover:text-gray-600 dark:text-dark-500 dark:hover:text-gray-300 md:right-2.5 md:h-auto md:w-auto"
                :aria-label="t('modelPlaza.toolbar.clearSearch')"
                @click="$emit('update:search', '')"
              >
                <svg class="h-3.5 w-3.5" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
                  <path stroke-linecap="round" d="m6 6 12 12M18 6 6 18" />
                </svg>
              </button>
            </div>

            <label class="inline-flex shrink-0 cursor-pointer items-center gap-2 text-xs text-gray-600 dark:text-dark-300 max-md:ml-auto">
              <input
                type="checkbox"
                role="switch"
                class="peer sr-only"
                :checked="showOfficial"
                @change="$emit('update:showOfficial', ($event.target as HTMLInputElement).checked)"
              />
              <span aria-hidden="true" class="relative h-5 w-9 rounded-full bg-gray-300 transition-colors after:absolute after:left-0.5 after:top-0.5 after:h-4 after:w-4 after:rounded-full after:bg-white after:transition-transform peer-checked:bg-primary-600 peer-checked:after:translate-x-4 peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-primary-500 dark:bg-dark-600" />
              {{ t('modelPlaza.toolbar.showOfficial') }}
            </label>
            <slot name="actions" />
          </div>
        </template>
      </RecommendedGroupScope>
    </div>

    <PlazaGroupSummary
      class="w-full min-w-0"
      :group="group"
      :server-utc-offset="serverUtcOffset"
      :translate="t"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { observeGroupRows, type GroupRowsLayout } from '../observeGroupRows'
import RecommendedGroupScope from '../RecommendedGroupScope.vue'
import type { RecommendationScope } from '../recommendationScope'
import PlazaGroupSummary from './PlazaGroupSummary.vue'
import PlazaPlatformIcon from './PlazaPlatformIcon.vue'
import type { ModelPlazaGroup } from './types'
import { CN_SEGMENT, effectiveRate } from './plazaDisplay'
import type { PlazaTranslate } from './tableMessages'

const props = defineProps<{
  platforms: Array<{ platform: string; count: number }>
  groups: ModelPlazaGroup[]
  platform: string
  groupId: number | 'all'
  search: string
  modelCount: number
  totalModels: number
  group: ModelPlazaGroup | null
  showOfficial: boolean
  serverUtcOffset?: string | null
  translate: PlazaTranslate
  platformLabel: (platform: string) => string
  /** 归入国模集合的分组 id，由当前前缀配置决定。 */
  cnGroupIds: number[]
  scope: RecommendationScope
  recommendationAvailable: boolean
  recommendationLabel: string
}>()

defineEmits<{
  'update:platform': [value: string]
  'update:groupId': [value: number | 'all']
  'update:search': [value: string]
  'update:scope': [value: RecommendationScope]
  'update:showOfficial': [value: boolean]
}>()

const groupOptionsId = useId()
const t: PlazaTranslate = (key, values) => props.translate(key, values)

const groupRowRef = ref<HTMLElement | null>(null)
const groupMeasureRef = ref<HTMLElement | null>(null)
const groupLayout = ref<GroupRowsLayout | null>(null)
const groupsExpanded = ref(false)

watch([groupRowRef, groupMeasureRef], ([container, measure], _previous, onCleanup) => {
  if (!container || !measure) return
  onCleanup(observeGroupRows(container, measure,
    (count) => t('modelPlaza.toolbar.moreGroups', { count }),
    (layout) => {
      const active = container.ownerDocument.activeElement as HTMLElement | null
      const focused = active && container.contains(active) ? active : null
      const lostToggle = focused?.hasAttribute('data-row-toggle') && !layout.canCollapse
      const lostGroup = !groupsExpanded.value && focused?.hasAttribute('data-group-choice') &&
        !layout.visibleIds.includes(Number(focused.dataset.groupChoice))
      groupLayout.value = layout
      if (!layout.canCollapse) groupsExpanded.value = false
      if (lostToggle || lostGroup) void nextTick(() => container.querySelector<HTMLButtonElement>('[data-group-all]')?.focus())
    }))
}, { flush: 'post' })

const filteredGroups = computed(() => {
  if (props.platform === 'all') return props.groups
  if (props.platform === CN_SEGMENT) {
    return props.groups.filter((g) => props.cnGroupIds.includes(g.id))
  }
  return props.groups.filter(
    (g) => g.platform === props.platform && !props.cnGroupIds.includes(g.id)
  )
})

const visibleGroups = computed(() => {
  const list = filteredGroups.value
  if (groupsExpanded.value || !groupLayout.value?.canCollapse) return list
  return groupLayout.value.visibleIds.flatMap((id) => {
    const group = list.find((item) => item.id === id)
    return group ? [group] : []
  })
})
const hiddenGroupCount = computed(() => groupLayout.value?.hiddenCount ?? 0)

function pillClass(active: boolean): string {
  return active
    ? 'bg-primary-50 text-primary-700 ring-1 ring-inset ring-primary-300/70 shadow-sm dark:bg-primary-500/15 dark:text-primary-200 dark:ring-primary-500/40'
    : 'text-gray-600 hover:bg-white hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-white'
}

function toggleGroups() {
  groupsExpanded.value = !groupsExpanded.value
}

watch(
  () => props.platform,
  () => {
    groupsExpanded.value = false
  }
)

</script>

<style scoped>
.pill {
  @apply inline-flex shrink-0 items-center gap-1.5 rounded-xl px-3 py-1.5 text-[13px] font-medium transition;
}

.segment {
  @apply inline-flex shrink-0 items-center gap-2 rounded-[10px] px-3.5 py-1.5 text-[13px] font-medium transition;
}

.count {
  @apply rounded-md bg-gray-200/70 px-1.5 py-0.5 font-mono text-[11px] font-normal text-gray-500 dark:bg-dark-700 dark:text-dark-400;
}

.count-active {
  @apply bg-primary-100/80 text-primary-700 dark:bg-primary-500/20 dark:text-primary-200;
}
@media (max-width: 639px) {
  .segment, .pill { min-height: 44px; }
  .segment { padding-inline: 0.5rem; gap: 0.25rem; }
}
</style>
