<!-- 首页与 Main 共用模型视角、最低价展示和表格；推荐范围只收窄公开可见目录。 -->
<template>
  <div>
    <!-- loading -->
    <div v-if="state === 'loading'" class="plaza-skeleton card p-6">
      <div class="h-5 w-40 animate-pulse rounded bg-gray-200 dark:bg-dark-700"></div>
      <div class="mt-4 space-y-3">
        <div v-for="i in 4" :key="i" class="h-10 animate-pulse rounded-lg bg-gray-100 dark:bg-dark-800"></div>
      </div>
    </div>

    <!-- fallback (error / empty) -->
    <slot v-else-if="state === 'fallback'" name="fallback" />

    <!-- ready -->
    <div v-else>
      <!-- 工具栏 -->
      <div class="mb-6 space-y-4 rounded-2xl border border-gray-200/70 bg-white p-4 shadow-sm dark:border-dark-700/60 dark:bg-dark-800/50">
        <div class="flex flex-wrap items-center gap-1 rounded-2xl bg-gray-50/90 p-1.5 ring-1 ring-inset ring-gray-200/60 dark:bg-dark-900/40 dark:ring-dark-700/60">
          <button
            type="button"
            class="segment"
            :class="pillClass(platform === 'all')"
            :aria-pressed="platform === 'all'"
            @click="selectPlatform('all')"
          >
            全部
            <span class="count" :class="{ 'count-active': platform === 'all' }">{{ totalModels }}</span>
          </button>
          <button
            v-for="item in platformTabs"
            :key="item.platform"
            type="button"
            class="segment"
            :class="pillClass(platform === item.platform)"
            :aria-pressed="platform === item.platform"
            @click="selectPlatform(item.platform)"
          >
            <PlazaPlatformIcon :platform="item.platform" />
            {{ segmentLabel(item.platform) }}
            <span class="count" :class="{ 'count-active': platform === item.platform }">{{ item.count }}</span>
          </button>
        </div>
        <div class="flex items-start gap-2">
          <span class="shrink-0 pt-1.5 text-[11px] font-semibold uppercase tracking-wider text-gray-400 dark:text-dark-500">分组</span>
          <div ref="groupRowRef" class="relative min-w-0 flex-1">
            <div id="home-group-options" data-group-options class="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                class="pill order-first"
                data-group-all
                :class="pillClass(activeGroupId === 'all')"
                :aria-pressed="activeGroupId === 'all'"
                @click="selectGroup('all')"
              >全部分组 <span class="text-[11px] font-normal opacity-70">最低价</span></button>
              <button
                v-for="group in visibleGroupTags"
                :key="group.id"
                type="button"
                class="pill max-w-[min(16rem,100%)]"
                :data-group-choice="group.id"
                :class="pillClass(activeGroupId === group.id)"
                :aria-pressed="activeGroupId === group.id"
                @click="selectGroup(group.id)"
              >
                <span class="min-w-0 truncate">{{ group.name }}</span>
                <span class="font-mono text-[11px] opacity-75">{{ effectiveRate(group) }}x</span>
              </button>
              <button
                v-if="groupLayout?.canCollapse"
                data-row-toggle
                :class="{ '-order-1': !groupsExpanded && groupLayout?.controlBeforeGroups }"
                aria-controls="home-group-options"
                type="button"
                class="rounded-xl px-3 py-1.5 text-[13px] font-medium text-gray-500 transition hover:bg-gray-50 hover:text-gray-900 dark:text-dark-400 dark:hover:bg-dark-700/60 dark:hover:text-white"
                :aria-expanded="groupsExpanded"
                @click="groupsExpanded = !groupsExpanded"
              >{{ groupsExpanded ? '收起分组' : `更多分组（${hiddenGroupCount}）` }}</button>
            </div>
            <div
              ref="groupMeasureRef" :data-selected-id="activeGroupId"
              aria-hidden="true" inert
              class="pointer-events-none invisible absolute inset-x-0 top-0 flex h-0 flex-wrap items-center gap-1.5 overflow-hidden"
            >
              <span data-row-leading class="pill">全部分组 <span class="text-[11px] font-normal opacity-70">最低价</span></span>
              <span v-for="item in segmentGroups" :key="item.id" :data-row-id="item.id" class="pill max-w-[min(16rem,100%)]">
                <span class="min-w-0 truncate">{{ item.name }}</span>
                <span class="font-mono text-[11px] opacity-75">{{ effectiveRate(item) }}x</span>
              </span>
              <span data-row-more class="absolute left-0 top-0 w-max rounded-xl px-3 py-1.5 text-[13px] font-medium"></span>
            </div>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <p class="text-xs text-gray-400 dark:text-dark-500">{{ filteredRows.length }} 个模型 · {{ allGroups.length }} 个分组</p>
          <div class="relative w-full sm:w-72">
            <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-dark-500" />
            <input
              v-model="search"
              type="search"
              class="input rounded-full py-1.5 pl-9 pr-9 text-[13px]"
              placeholder="搜索模型"
              aria-label="搜索模型"
            />
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-end gap-3 border-t border-gray-100 pt-3 dark:border-dark-700/60">
          <RecommendedGroupScope
            v-model="groupScope"
            :available="recommendedScopeActive"
            :label="recommendedLabel"
          >
            <template #footer-controls>
              <label class="flex items-center gap-2 text-sm text-gray-600 dark:text-dark-300">
                <Toggle v-model="showOfficial" />
                <span>显示官方价格</span>
              </label>
            </template>
          </RecommendedGroupScope>
        </div>
      </div>

      <p v-if="copyStatus" role="status" aria-live="polite" class="mb-3 text-sm text-gray-600 dark:text-dark-300">{{ copyStatus }}</p>
      <PlazaResults
        v-if="visibleSections.length > 0"
        :sections="visibleSections"
        :show-groups="activeGroupId === 'all'"
        :is-group-mode="activeGroupId !== 'all'"
        :show-official="showOfficial"
        @select-group="selectGroup"
        @copy-model="copyModel"
      />
      <div v-else class="card p-10 text-center text-sm text-gray-500 dark:text-dark-400">
        没有匹配的模型，换个关键字或分组试试。
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { observeGroupRows, type GroupRowsLayout } from "../../../sources-ui/observeGroupRows";
import RecommendedGroupScope from "../../../sources-ui/RecommendedGroupScope.vue";
import { readRecommendationSettings, resolveRecommendationScope, type RecommendationScope } from "../../../sources-ui/recommendationScope";
import Icon from "./Icon.vue";
import PlazaPlatformIcon from "../../../sources-ui/model-plaza/PlazaPlatformIcon.vue";
import PlazaResults from "../../../sources-ui/model-plaza/PlazaResults.vue";
import Toggle from "./Toggle.vue";
import {
  buildPlazaRows, CN_SEGMENT, createDomesticMatcher, effectiveRate, groupSegment,
  isDomesticSection, rowSegment, sortPlatforms, type PlazaRow,
} from "../../../sources-ui/model-plaza/plazaDisplay";
import { segmentLabel, unwrapPlaza, type PlazaData, type PlazaGroup } from "./plaza";

type State = "loading" | "ready" | "fallback";
const state = ref<State>("loading");
const data = ref<PlazaData | null>(null);
const platform = ref("all");
const activeGroupId = ref<number | "all">("all");
const search = ref("");
const showOfficial = ref(true);
const copyStatus = ref("");
let copyAttempt = 0;
let controller: AbortController | null = null;

const rawGroups = computed<PlazaGroup[]>(() => data.value?.groups ?? []);
// The admin's recommended groups (shared with the create-key dialog) open the list;
// the scope buttons reveal everything. Without a usable recommendation the list is unchanged.
const recommendedIds = ref<number[]>([]);
const recommendedLabel = ref("站长推荐");
const showAllGroups = ref(false);
const groupScope = computed<RecommendationScope>({
  get: () => showAllGroups.value ? "all" : "recommended",
  set: (value) => { showAllGroups.value = value === "all"; },
});
const recommendation = computed(() => resolveRecommendationScope(rawGroups.value, recommendedIds.value, groupScope.value));
const recommendedScopeActive = computed(() => recommendation.value.available);
const allGroups = computed<PlazaGroup[]>(() => recommendation.value.groups);

const isDomestic = computed(() => createDomesticMatcher(data.value?.cn_prefixes));
const allRows = computed(() => buildPlazaRows(allGroups.value, "all"));
const totalModels = computed(() => allRows.value.length);
const platformTabs = computed(() => {
  const counts = new Map<string, number>();
  for (const row of allRows.value) {
    const segment = rowSegment(row, isDomestic.value);
    counts.set(segment, (counts.get(segment) ?? 0) + 1);
  }
  return sortPlatforms([...counts.keys()]).map((platform) => ({ platform, count: counts.get(platform) ?? 0 }));
});
const platformTags = computed(() => ["all", ...platformTabs.value.map((tab) => tab.platform)]);
const cnGroupIds = computed(() => new Set(allGroups.value
  .filter((group) => groupSegment(group, isDomestic.value) === CN_SEGMENT).map((group) => group.id)));
const segmentGroups = computed(() => {
  if (platform.value === "all") return allGroups.value;
  if (platform.value === CN_SEGMENT) return allGroups.value.filter((group) => cnGroupIds.value.has(group.id));
  return allGroups.value.filter((group) => group.platform === platform.value && !cnGroupIds.value.has(group.id));
});
const groupRowRef = ref<HTMLElement | null>(null);
const groupMeasureRef = ref<HTMLElement | null>(null);
const groupLayout = ref<GroupRowsLayout | null>(null);
const groupsExpanded = ref(false);
watch([groupRowRef, groupMeasureRef], ([container, measure], _previous, onCleanup) => {
  if (!container || !measure) return;
  onCleanup(observeGroupRows(container, measure, (count) => `更多分组（${count}）`, (layout) => {
    const active = container.ownerDocument.activeElement as HTMLElement | null;
    const focused = active && container.contains(active) ? active : null;
    const lostToggle = focused?.hasAttribute("data-row-toggle") && !layout.canCollapse;
    const lostGroup = !groupsExpanded.value && focused?.hasAttribute("data-group-choice") &&
      !layout.visibleIds.includes(Number(focused.dataset.groupChoice));
    groupLayout.value = layout;
    if (!layout.canCollapse) groupsExpanded.value = false;
    if (lostToggle || lostGroup) void nextTick(() => container.querySelector<HTMLButtonElement>("[data-group-all]")?.focus());
  }));
}, { flush: "post" });
const visibleGroupTags = computed(() => {
  const groups = segmentGroups.value;
  if (groupsExpanded.value || !groupLayout.value?.canCollapse) return groups;
  return groupLayout.value.visibleIds.flatMap((id) => {
    const group = groups.find((item) => item.id === id);
    return group ? [group] : [];
  });
});
const hiddenGroupCount = computed(() => groupLayout.value?.hiddenCount ?? 0);
const rows = computed(() => buildPlazaRows(allGroups.value, activeGroupId.value));
const filteredRows = computed(() => {
  let list = rows.value;
  if (platform.value !== "all") list = list.filter((row) => rowSegment(row, isDomestic.value) === platform.value);
  const query = search.value.trim().toLowerCase();
  if (query) list = list.filter((row) => row.name.toLowerCase().includes(query));
  return list;
});
const visibleSections = computed(() => {
  const bySegment = new Map<string, PlazaRow[]>();
  for (const row of filteredRows.value) {
    const segment = rowSegment(row, isDomestic.value);
    const list = bySegment.get(segment) ?? [];
    list.push(row);
    bySegment.set(segment, list);
  }
  return sortPlatforms([...bySegment.keys()]).map((platform) => {
    const rows = bySegment.get(platform) ?? [];
    return {
      platform, label: segmentLabel(platform), rows,
      note: isDomesticSection(rows, isDomestic.value)
        ? data.value?.cn_note?.trim() || "按人民币定价，余额按 1:1 扣减" : "",
    };
  });
});

function selectPlatform(segment: string) {
  platform.value = segment;
  if (activeGroupId.value !== "all") {
    const group = allGroups.value.find((group) => group.id === activeGroupId.value);
    if (!group || (segment !== "all" && groupSegment(group, isDomestic.value) !== segment)) activeGroupId.value = "all";
  }
}
function selectGroup(id: number | "all") {
  if (id === "all") {
    activeGroupId.value = "all";
    return;
  }
  const group = allGroups.value.find((group) => group.id === id);
  if (!group) return;
  platform.value = groupSegment(group, isDomestic.value);
  activeGroupId.value = id;
}
async function copyModel(name: string) {
  const attempt = ++copyAttempt;
  copyStatus.value = "";
  try {
    await navigator.clipboard.writeText(name);
    if (attempt === copyAttempt) copyStatus.value = `已复制模型名称：${name}`;
  } catch {
    if (attempt === copyAttempt) copyStatus.value = "复制失败，请手动选择模型名称复制。";
  }
}
function pillClass(active: boolean): string {
  return active
    ? "bg-primary-50 text-primary-700 ring-1 ring-inset ring-primary-300/70 shadow-sm dark:bg-primary-500/15 dark:text-primary-200 dark:ring-primary-500/40"
    : "text-gray-600 hover:bg-white hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-white";
}
watch(platform, () => { groupsExpanded.value = false; });
// 切回推荐分组后，当前平台可能已不在可选范围内。
watch(platformTags, (tags) => {
  if (!tags.includes(platform.value)) selectPlatform("all");
});
// 平台里不再有当前选中的分组时，重置为「全部分组」。
watch(segmentGroups, (groups) => {
  if (activeGroupId.value !== "all" && !groups.some((g) => g.id === activeGroupId.value)) {
    activeGroupId.value = "all";
  }
});

async function fetchPlaza() {
  controller = new AbortController();
  try {
    const res = await fetch("/api/v1/model-plaza", { credentials: "omit", signal: controller.signal });
    if (!res.ok) throw new Error(`status ${res.status}`);
    const parsed = unwrapPlaza(await res.json());
    if (!parsed || parsed.groups.length === 0) {
      state.value = "fallback";
      return;
    }
    data.value = parsed;
    state.value = "ready";
  } catch {
    // 任意失败（404 未开启、401、网络、形状不对）都静默回退，不显示报错。
    state.value = "fallback";
  }
}

async function fetchRecommended() {
  // Older backends do not send this field; then every group is shown, as before.
  try {
    const res = await fetch("/api/v1/settings/public", { credentials: "omit" });
    if (!res.ok) return;
    const body = await res.json();
    const payload = body && typeof body === "object" && "data" in body ? body.data : body;
    const settings = readRecommendationSettings(payload);
    recommendedIds.value = settings.ids;
    recommendedLabel.value = settings.label;
  } catch {
    // Settings unavailable: keep the full list.
  }
}

onMounted(() => {
  void fetchRecommended();
  void fetchPlaza();
});
onBeforeUnmount(() => controller?.abort());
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
  .segment, .pill {
    min-height: 44px;
  }
}
</style>
