<template>
  <div
    class="plaza-toolbar flex min-w-0 flex-wrap items-center gap-x-2 gap-y-3 border p-3 shadow-sm sm:p-4 md:block md:space-y-4"
    @keydown="focusFilterOption"
  >
    <!-- 平台：一条胶囊轨道，选中项用主色浅底 + 描边，计数放在右侧 -->
    <fieldset class="platforms flex w-full min-w-0 flex-wrap items-center gap-1 p-1.5" :aria-label="t('modelPlaza.filters.platformLabel')">
      <button
        type="button"
        class="segment"
        :aria-pressed="platform === 'all'"
        @click="$emit('update:platform', 'all')"
      >
        {{ t('modelPlaza.filters.all') }}
        <span class="count">{{ totalModels }}</span>
      </button>
      <button
        v-for="item in platforms"
        :key="item.platform"
        type="button"
        class="segment"
        :aria-pressed="platform === item.platform"
        @click="$emit('update:platform', item.platform)"
      >
        <span
          v-if="item.platform === CN_SEGMENT"
          class="flex h-4 w-4 shrink-0 items-center justify-center"
        >
          <svg class="h-4 w-4" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M20 7l-8-4-8 4m16 0l-8 4m8-4v10l-8 4m0-10L4 7m8 4v10M4 7v10l8 4" />
          </svg>
        </span>
        <ModelHubIcon v-else-if="item.platform === HUB_SEGMENT" class="size-4" />
        <PlazaPlatformIcon v-else :platform="item.platform" />
        <span class="min-w-0">{{ platformLabel(item.platform) }}</span>
        <span class="count">{{ item.count }}</span>
      </button>
    </fieldset>

    <!-- 分组倍率：价格的计算口径，默认「全部 · 最低价」 -->
    <div class="flex w-full items-start gap-2">
      <span class="group-label shrink-0 text-xs font-medium">
        {{ t('modelPlaza.filters.groupLabel') }}
      </span>
      <div ref="groupRowRef" class="relative min-w-0 flex-1">
        <fieldset
          :id="groupOptionsId"
          data-group-options
          class="flex min-w-0 flex-wrap items-center gap-1.5"
          :aria-label="t('modelPlaza.filters.groupLabel')"
          @keydown.esc="collapseGroups"
        >
          <button data-group-all type="button" class="pill order-first" :aria-pressed="groupId === 'all'" @click="$emit('update:groupId', 'all')">
            {{ t('modelPlaza.filters.all') }}
            <span v-if="showLowest" class="text-[11px] font-normal">{{ t('modelPlaza.filters.lowestSuffix') }}</span>
          </button>
          <button
            v-for="group in visibleGroups"
            :key="group.id"
            type="button"
            class="pill max-w-[min(16rem,100%)]"
            :data-group-choice="group.id"
            :title="group.name"
            :aria-pressed="groupId === group.id"
            @click="$emit('update:groupId', group.id)"
          >
            <ModelHubIcon v-if="group.model_hub" :icon="group.model_hub.icon" class="size-4" />
            <span class="min-w-0 truncate">{{ group.name }}</span>
            <span class="shrink-0 font-mono text-[11px]">{{ effectiveRate(group) }}x</span>
          </button>
          <button
            v-if="groupLayout?.canCollapse"
            data-row-toggle
            :class="{ '-order-1': !groupsExpanded && groupLayout?.controlBeforeGroups }"
            :aria-expanded="groupsExpanded"
            :aria-controls="groupOptionsId"
            type="button"
            class="pill more-groups"
            @click="toggleGroups"
          >
            {{ groupsExpanded ? t('modelPlaza.toolbar.collapseGroups') : t('modelPlaza.toolbar.moreGroups', { count: hiddenGroupCount }) }}
          </button>
        </fieldset>
        <div
          ref="groupMeasureRef"
          :data-selected-id="groupId"
          aria-hidden="true" inert
          class="pointer-events-none invisible absolute inset-x-0 top-0 flex h-0 flex-wrap items-center gap-1.5 overflow-hidden"
        >
          <span data-row-leading class="pill">
            {{ t('modelPlaza.filters.all') }}
            <span v-if="showLowest" class="text-[11px] font-normal">{{ t('modelPlaza.filters.lowestSuffix') }}</span>
          </span>
          <span v-for="item in filteredGroups" :key="item.id" :data-row-id="item.id" class="pill max-w-[min(16rem,100%)]">
            <span v-if="item.model_hub" class="size-4 shrink-0"></span>
            <span class="min-w-0 truncate">{{ item.name }}</span>
            <span class="shrink-0 font-mono text-[11px]">{{ effectiveRate(item) }}x</span>
          </span>
          <span data-row-more class="pill more-groups absolute left-0 top-0 w-max"></span>
        </div>
      </div>
    </div>

    <div v-if="capabilities?.length" class="flex w-full items-start gap-2">
      <span class="group-label shrink-0 text-xs font-medium">{{ t('modelPlaza.hub.capability') }}</span>
      <fieldset class="flex min-w-0 flex-wrap items-center gap-1.5" :aria-label="t('modelPlaza.hub.capability')">
        <button
          v-for="value in ['all', ...capabilities]"
          :key="value"
          type="button"
          class="pill"
          :data-capability="value"
          :aria-pressed="capability === value"
          @click="$emit('update:capability', value)"
        >
          {{ value === 'all' ? t('modelPlaza.filters.all') : t(`modelPlaza.hub.capabilities.${value}`) }}
        </button>
      </fieldset>
    </div>

    <!-- 搜索、计数与导出（导出做成低存在感的图标，不影响主视觉） -->
    <!-- Flatten the controls on phones to bring the same search field above the filters. -->
    <div class="contents flex-wrap items-center justify-between gap-3 md:flex">
      <p role="status" aria-atomic="true" class="mr-auto text-xs text-muted md:mr-0">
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
            <PlazaSearch
              ref="searchField"
              class="order-first w-full md:order-none md:w-64"
              :model-value="search"
              :translate="t"
              @update:model-value="$emit('update:search', $event)"
            />
            <label v-if="showReferenceSwitch" class="official-switch inline-flex cursor-pointer items-center gap-2 text-xs max-md:ml-auto">
              <input
                type="checkbox"
                role="switch"
                class="sr-only"
                :checked="showOfficial"
                @change="$emit('update:showOfficial', ($event.target as HTMLInputElement).checked)"
              />
              <span aria-hidden="true" class="switch-track" />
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
import { focusFilterOption } from './plazaKeyboard'
import PlazaSearch from './PlazaSearch.vue'
import PlazaGroupSummary from './PlazaGroupSummary.vue'
import PlazaPlatformIcon from './PlazaPlatformIcon.vue'
import type { ModelPlazaGroup } from './types'
import ModelHubIcon from './ModelHubIcon.vue'
import { CN_SEGMENT, HUB_SEGMENT, effectiveRate, publishedHubModels } from './plazaDisplay'
import { hubReferencePrices } from './hubPrices'
import type { PlazaTranslate } from './tableMessages'

const props = defineProps<{
  platforms: Array<{ platform: string; count: number }>
  groups: ModelPlazaGroup[]
  platform: string
  groupId: number | 'all'
  capabilities?: string[]
  capability?: string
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
  'update:capability': [value: string]
  'update:search': [value: string]
  'update:scope': [value: RecommendationScope]
  'update:showOfficial': [value: boolean]
}>()

const groupOptionsId = useId()
const t: PlazaTranslate = (key, values) => props.translate(key, values)

const searchField = ref<InstanceType<typeof PlazaSearch> | null>(null)
defineExpose({ clearSearch: () => searchField.value?.clear() })

const groupRowRef = ref<HTMLElement | null>(null)
const groupMeasureRef = ref<HTMLElement | null>(null)
const groupLayout = ref<GroupRowsLayout | null>(null)
const groupsExpanded = ref(false)

watch([groupRowRef, groupMeasureRef], ([container, measure], _previous, onCleanup) => {
  if (!container || !measure) return
  onCleanup(observeGroupRows(container, measure,
    (count) => t('modelPlaza.toolbar.moreGroups', { count }),
    (layout) => {
      groupLayout.value = layout
      if (!layout.canCollapse) groupsExpanded.value = false
    }))
}, { flush: 'post' })

const filteredGroups = computed(() => {
  if (props.platform === 'all') return props.groups
  if (props.platform === CN_SEGMENT) {
    return props.groups.filter((g) => props.cnGroupIds.includes(g.id))
  }
  return props.groups.filter(
    (g) => (g.model_hub ? HUB_SEGMENT : g.platform) === props.platform && !props.cnGroupIds.includes(g.id)
  )
})

const showLowest = computed(() => !filteredGroups.value.some(group => group.model_hub))

const showReferenceSwitch = computed(() => {
  const groups = props.group ? [props.group] : filteredGroups.value
  return !groups.length || groups.some(group =>
    !group.model_hub || publishedHubModels(group).some(hub => hubReferencePrices(hub).length > 0)
  )
})

const visibleGroups = computed(() => {
  const list = filteredGroups.value
  if (groupsExpanded.value || !groupLayout.value?.canCollapse) return list
  // Keep the selected button mounted while the new platform's widths are measured.
  const ids = groupLayout.value.visibleIds
  const visible = props.groupId !== 'all' && !ids.includes(props.groupId) ? [props.groupId, ...ids] : ids
  return visible.flatMap((id) => {
    const group = list.find((item) => item.id === id)
    return group ? [group] : []
  })
})
const hiddenGroupCount = computed(() => groupLayout.value?.hiddenCount ?? 0)

// Reordering a long selected group can blur the same DOM node when Vue moves it.
watch([visibleGroups, () => groupLayout.value?.canCollapse], () => {
  const row = groupRowRef.value
  const focused = row?.ownerDocument.activeElement
  if (!row || !(focused instanceof HTMLButtonElement) || !row.contains(focused)) return
  void nextTick(() => {
    if (!row.isConnected || row.ownerDocument.activeElement !== row.ownerDocument.body) return
    const target = row.contains(focused) ? focused : row.querySelector<HTMLButtonElement>('[data-group-all]')
    target?.focus()
  })
})

function toggleGroups(event: MouseEvent) {
  const visible = new Set(groupLayout.value?.visibleIds)
  groupsExpanded.value = !groupsExpanded.value
  // Keyboard activation should reach the newly revealed buttons before the footer.
  if (groupsExpanded.value && event.detail === 0) {
    const firstNew = filteredGroups.value.find(group => !visible.has(group.id))
    if (firstNew) void nextTick(() => {
      groupRowRef.value?.querySelector<HTMLButtonElement>(`[data-group-choice="${firstNew.id}"]`)?.focus()
    })
  }
}

function collapseGroups(event: KeyboardEvent) {
  if (!groupsExpanded.value || event.isComposing) return
  event.preventDefault()
  event.stopPropagation()
  groupsExpanded.value = false
  void nextTick(() => groupRowRef.value?.querySelector<HTMLButtonElement>('[data-row-toggle]')?.focus())
}

watch(
  () => props.platform,
  () => {
    groupsExpanded.value = false
  }
)

</script>

<style scoped>
.plaza-toolbar {
  --filter-height: var(--su-control-height);
  --accent: var(--color-primary-700);
  background-color: var(--console-surface);
  border-color: var(--console-line);
  border-radius: var(--su-panel-radius);
  color: var(--console-text);
}
.dark .plaza-toolbar { --accent: var(--color-primary-300); }
.platforms, .plaza-toolbar :deep([data-recommendation-controls] > [role="group"]) {
  background: var(--console-soft);
  border-radius: var(--su-panel-radius);
  box-shadow: inset 0 0 0 1px var(--console-line);
}
.group-label { line-height: var(--filter-height); color: var(--console-muted); }
.pill, .segment, .plaza-toolbar :deep(.scope-button) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  gap: 0.375rem;
  min-height: var(--filter-height);
  padding: 0.375rem 0.75rem;
  border-radius: var(--su-control-radius);
  font-size: 0.8125rem;
  font-weight: 500;
  line-height: 1.25rem;
  color: var(--console-text);
  transition: background-color var(--su-transition), color var(--su-transition), box-shadow var(--su-transition);
}
.segment, .more-groups, [data-group-all], [data-row-leading] {
  max-width: 100%;
  overflow-wrap: anywhere;
}
.segment { gap: 0.5rem; padding-inline: 0.875rem; }
.pill:hover, .segment:hover, .plaza-toolbar :deep(.scope-button:hover) {
  color: var(--console-strong);
  background: var(--console-hover);
}
.pill[aria-pressed="true"], .segment[aria-pressed="true"], .plaza-toolbar :deep(.scope-button[aria-pressed="true"]) {
  color: var(--accent);
  background: color-mix(in srgb, var(--accent) 8%, var(--console-surface));
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 38%, transparent);
}
.count {
  flex-shrink: 0;
  border-radius: var(--console-radius-inner, 4px);
  background: var(--console-line);
  padding: 0.125rem 0.375rem;
  font: 400 0.6875rem/1rem var(--font-mono, monospace);
}
[aria-pressed="true"] .count { background: color-mix(in srgb, var(--accent) 12%, transparent); }
.more-groups { color: var(--accent); }
.official-switch { min-height: var(--filter-height); }
.switch-track {
  width: 2.25rem;
  height: 1.25rem;
  flex-shrink: 0;
  padding: 0.125rem;
  border-radius: 999px;
  background: var(--console-muted);
  transition: background-color var(--su-transition);
}
.switch-track::after {
  content: '';
  display: block;
  width: 1rem;
  height: 1rem;
  border-radius: 50%;
  background: var(--console-surface);
  transition: transform var(--su-transition);
}
.official-switch input:checked + .switch-track { background: var(--accent); }
.official-switch input:checked + .switch-track::after { transform: translateX(1rem); }
.official-switch input:focus-visible + .switch-track {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
}
@media (max-width: 767px) {
  .plaza-toolbar { --filter-height: 44px; reading-flow: flex-visual; }
  .segment { padding-inline: 0.5rem; gap: 0.25rem; }
}
</style>
