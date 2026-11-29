<!-- 首页价格区：同源读取公开模型广场接口，渲染平台/分组标签、搜索、官方价开关与
     每个分组一张卡片（语言 / 生图 / 视频各自表头）。请求中 / 成功 / 失败三态；
     失败或空数据时静默回退到父组件通过 #fallback 提供的静态价格表。 -->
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
        <div
          v-if="recommendedScopeActive"
          role="group"
          aria-label="分组范围"
          class="inline-flex max-w-full flex-wrap gap-1 rounded-2xl bg-gray-50/90 p-1.5 ring-1 ring-inset ring-gray-200/60 dark:bg-dark-900/40 dark:ring-dark-700/60"
        >
          <button
            type="button"
            class="pill max-w-full break-words"
            :class="pillClass(!showAllGroups)"
            :aria-pressed="!showAllGroups"
            @click="showAllGroups = false"
          >{{ recommendedLabel }}</button>
          <button
            type="button"
            class="pill"
            :class="pillClass(showAllGroups)"
            :aria-pressed="showAllGroups"
            @click="showAllGroups = true"
          >全部分组</button>
        </div>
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
              >全部分组</button>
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
                <span class="font-mono text-[11px] opacity-75">{{ group.rate_multiplier }}x</span>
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
              <span data-row-leading class="pill">全部分组</span>
              <span v-for="item in segmentGroups" :key="item.id" :data-row-id="item.id" class="pill max-w-[min(16rem,100%)]">
                <span class="min-w-0 truncate">{{ item.name }}</span>
                <span class="font-mono text-[11px] opacity-75">{{ item.rate_multiplier }}x</span>
              </span>
              <span data-row-more class="absolute left-0 top-0 w-max rounded-xl px-3 py-1.5 text-[13px] font-medium"></span>
            </div>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3">
          <p class="text-xs text-gray-400 dark:text-dark-500">{{ visibleModelCount }} 个模型 · {{ visibleGroups.length }} 个分组</p>
          <div class="relative w-full sm:w-72">
            <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-dark-500" />
            <input
              v-model="search"
              type="search"
              class="input rounded-full py-1.5 pl-9 pr-9 text-[13px]"
              placeholder="搜索模型或分组"
              aria-label="搜索模型或分组"
            />
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-end gap-3 border-t border-gray-100 pt-3 dark:border-dark-700/60">
          <label class="flex items-center gap-2 text-sm text-gray-600 dark:text-dark-300">
            <Toggle v-model="showOfficial" />
            <span>显示官方价格</span>
          </label>
        </div>
      </div>

      <!-- 无结果 -->
      <div v-if="visibleGroups.length === 0" class="card p-10 text-center text-sm text-gray-500 dark:text-dark-400">
        没有匹配的模型，换个关键字或分组试试。
      </div>

      <!-- 分组卡片 -->
      <div v-else class="space-y-6">
        <section v-for="view in visibleGroups" :key="view.id" class="card overflow-hidden">
          <header class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 px-5 py-4 dark:border-dark-700">
            <div class="min-w-0">
              <h3 class="truncate text-base font-semibold text-gray-900 dark:text-white">{{ view.name }}</h3>
              <p v-if="view.description" class="mt-0.5 truncate text-xs text-gray-500 dark:text-dark-400">{{ view.description }}</p>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <span class="badge badge-gray">{{ view.modelCount }} 个模型</span>
              <span class="badge badge-primary font-mono">倍率 {{ view.rateLabel }}</span>
            </div>
          </header>

          <!-- 语言模型 -->
          <div v-if="view.language.length" class="plaza-subhead">
            语言模型 <span class="plaza-unit">每 100 万 tokens</span>
          </div>
          <div v-if="view.language.length" class="table-container !rounded-none !border-x-0 !border-t-0">
            <table class="table min-w-[760px] tabular-nums">
              <thead>
                <tr>
                  <th class="w-[26%]">模型</th>
                  <th class="w-[14%]">上下文</th>
                  <th class="plaza-num-head">输入</th>
                  <th class="plaza-num-head">输出</th>
                  <th class="plaza-num-head">缓存写入</th>
                  <th class="plaza-num-head">缓存读取</th>
                </tr>
              </thead>
              <tbody>
                <template v-for="m in view.language" :key="m.key">
                  <tr v-for="(tier, ti) in m.tiers" :key="m.key + ti" class="align-top">
                    <td v-if="ti === 0" :rowspan="m.tiers.length" class="align-middle">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span class="break-words font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
                        <span v-for="b in m.badges" :key="b" class="plaza-badge-mini">{{ b }}</span>
                      </div>
                    </td>
                    <td class="font-mono text-xs text-gray-500 dark:text-dark-400">{{ tier.context || '—' }}</td>
                    <td class="plaza-num"><PlazaCell :paid="tier.input" :official="tier.official?.input" /></td>
                    <td class="plaza-num"><PlazaCell :paid="tier.output" :official="tier.official?.output" /></td>
                    <td class="plaza-num"><PlazaCell :paid="tier.cacheWrite" :extra="tier.cacheExtra" :official="tier.official?.cacheWrite" /></td>
                    <td class="plaza-num"><PlazaCell :paid="tier.cacheRead" :official="tier.official?.cacheRead" /></td>
                  </tr>
                </template>
              </tbody>
            </table>
          </div>

          <!-- 生图模型 -->
          <div v-if="view.image.length" class="plaza-subhead">生图模型 <span class="plaza-unit">每张</span></div>
          <div v-if="view.image.length" class="table-container !rounded-none !border-x-0 !border-t-0">
            <table class="table min-w-[420px] tabular-nums">
              <thead><tr><th class="w-[70%]">模型</th><th class="plaza-num-head">价格</th></tr></thead>
              <tbody>
                <tr v-for="m in view.image" :key="m.key">
                  <td>
                    <span class="font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
                    <span v-for="b in m.badges" :key="b" class="plaza-badge-mini ml-1.5">{{ b }}</span>
                  </td>
                  <td class="plaza-num"><PlazaCell :paid="m.price" :official="m.official" /></td>
                </tr>
              </tbody>
            </table>
          </div>

          <!-- 视频模型 -->
          <div v-if="view.video.length" class="plaza-subhead">视频模型 <span class="plaza-unit">每条</span></div>
          <div v-if="view.video.length" class="table-container !rounded-none !border-x-0 !border-t-0">
            <table class="table min-w-[420px] tabular-nums">
              <thead><tr><th class="w-[70%]">模型</th><th class="plaza-num-head">价格</th></tr></thead>
              <tbody>
                <tr v-for="m in view.video" :key="m.key">
                  <td>
                    <span class="font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
                    <span v-for="b in m.badges" :key="b" class="plaza-badge-mini ml-1.5">{{ b }}</span>
                  </td>
                  <td class="plaza-num"><PlazaCell :paid="m.price" :official="m.official" /></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { observeGroupRows, type GroupRowsLayout } from "../../../sources-ui/observeGroupRows";
import Icon from "./Icon.vue";
import PlazaPlatformIcon from "./PlazaPlatformIcon.vue";
import Toggle from "./Toggle.vue";
import PlazaCell from "./PlazaCell.vue";
import {
  buildGroupView,
  groupsForSegment,
  restrictGroups,
  searchGroups,
  segmentLabel,
  unwrapPlaza,
  visibleSegments,
  type PlazaData,
  type PlazaGroup,
} from "./plaza";

type State = "loading" | "ready" | "fallback";
const state = ref<State>("loading");
const data = ref<PlazaData | null>(null);
const platform = ref("all");
const activeGroupId = ref<number | "all">("all");
const search = ref("");
const showOfficial = ref(false);
let controller: AbortController | null = null;

const rawGroups = computed<PlazaGroup[]>(() => data.value?.groups ?? []);
// The admin's recommended groups (shared with the create-key dialog) open the list;
// the scope buttons reveal everything. Without a usable recommendation the list is unchanged.
const recommendedIds = ref<number[]>([]);
const recommendedLabel = ref("站长推荐");
const showAllGroups = ref(false);
const recommendedGroups = computed(() => restrictGroups(rawGroups.value, recommendedIds.value));
const recommendedScopeActive = computed(
  () => rawGroups.value.some((group) => recommendedIds.value.includes(group.id)),
);
const allGroups = computed<PlazaGroup[]>(() =>
  recommendedScopeActive.value && !showAllGroups.value ? recommendedGroups.value : rawGroups.value,
);

const platformTags = computed(() => ["all", ...visibleSegments(allGroups.value)]);
function modelCount(groups: PlazaGroup[]): number {
  return new Set(groups.flatMap((group) => group.models.map((model) => `${model.platform}:${model.name}`))).size;
}
const totalModels = computed(() => modelCount(allGroups.value));
const platformTabs = computed(() => platformTags.value.slice(1).map((platform) => ({
  platform,
  count: modelCount(groupsForSegment(allGroups.value, platform)),
})));
const segmentGroups = computed(() => groupsForSegment(allGroups.value, platform.value));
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
const filteredGroups = computed(() => {
  let groups = segmentGroups.value;
  if (activeGroupId.value !== "all") groups = groups.filter((g) => g.id === activeGroupId.value);
  return searchGroups(groups, search.value);
});
const visibleModelCount = computed(() => modelCount(filteredGroups.value));
const visibleGroups = computed(() => filteredGroups.value.map((group) => buildGroupView(group, showOfficial.value)));

function selectPlatform(seg: string) {
  platform.value = seg;
  activeGroupId.value = "all";
}
function selectGroup(id: number | "all") {
  if (id === "all") {
    activeGroupId.value = "all";
    return;
  }
  const group = allGroups.value.find((group) => group.id === id);
  if (!group) return;
  platform.value = group.platform;
  activeGroupId.value = id;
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
    const ids = payload?.key_recommended_group_ids;
    if (Array.isArray(ids)) {
      recommendedIds.value = ids.filter((id) => Number.isInteger(id) && id > 0);
    }
    const label = payload?.key_recommended_label;
    recommendedLabel.value = typeof label === "string" && label.trim() ? label.trim() : "站长推荐";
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
.plaza-subhead {
  @apply flex items-center gap-2 px-5 pt-4 pb-1 text-xs font-semibold uppercase tracking-wide text-gray-500 dark:text-dark-400;
}
.plaza-unit {
  @apply font-normal normal-case text-gray-400 dark:text-dark-500;
}
.plaza-num-head {
  @apply text-right;
}
.plaza-num {
  @apply text-right font-mono;
}
.plaza-badge-mini {
  @apply inline-flex rounded-md bg-gray-100 px-1.5 py-0.5 font-mono text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300;
}
</style>
