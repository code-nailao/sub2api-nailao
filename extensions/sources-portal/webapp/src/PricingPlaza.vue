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
      <div class="mb-6 space-y-3">
        <div class="flex flex-wrap gap-2">
          <button
            v-for="seg in platformTags"
            :key="seg"
            type="button"
            class="plaza-tag"
            :class="seg === platform ? 'plaza-tag-on' : 'plaza-tag-off'"
            @click="selectPlatform(seg)"
          >
            {{ segmentLabel(seg) }}
          </button>
        </div>
        <div v-if="groupTags.length > 1" class="flex flex-wrap gap-2">
          <button
            v-for="tag in groupTags"
            :key="tag.id"
            type="button"
            class="plaza-tag plaza-tag-sm"
            :class="tag.id === activeGroupId ? 'plaza-tag-on' : 'plaza-tag-off'"
            @click="activeGroupId = tag.id"
          >
            {{ tag.name }}
          </button>
        </div>
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="relative w-full sm:max-w-xs">
            <Icon name="search" size="sm" class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400 dark:text-dark-500" />
            <input
              v-model="search"
              type="search"
              class="input pl-9"
              :placeholder="'搜索全部分组中的模型'"
              aria-label="搜索模型"
            />
          </div>
          <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
            <label
              v-if="recommendedScopeActive"
              class="flex items-center gap-2 text-sm text-gray-600 dark:text-dark-300"
            >
              <Toggle v-model="showAllGroups" />
              <span>显示全部分组</span>
            </label>
            <label class="flex items-center gap-2 text-sm text-gray-600 dark:text-dark-300">
              <Toggle v-model="showOfficial" />
              <span>显示官方价格</span>
            </label>
          </div>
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
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import Icon from "./Icon.vue";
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
// a switch reveals everything. Without a usable recommendation the list is unchanged.
const recommendedIds = ref<number[]>([]);
const showAllGroups = ref(false);
const recommendedGroups = computed(() => restrictGroups(rawGroups.value, recommendedIds.value));
const recommendedScopeActive = computed(
  () => recommendedGroups.value.length > 0 && recommendedGroups.value.length < rawGroups.value.length,
);
const allGroups = computed<PlazaGroup[]>(() =>
  recommendedScopeActive.value && !showAllGroups.value ? recommendedGroups.value : rawGroups.value,
);

const platformTags = computed(() => ["all", ...visibleSegments(allGroups.value)]);
const segmentGroups = computed(() => groupsForSegment(allGroups.value, platform.value));
const groupTags = computed(() => [
  { id: "all" as const, name: "全部分组" },
  ...segmentGroups.value.map((g) => ({ id: g.id, name: g.name })),
]);
const visibleGroups = computed(() => {
  let groups = segmentGroups.value;
  if (activeGroupId.value !== "all") groups = groups.filter((g) => g.id === activeGroupId.value);
  groups = searchGroups(groups, search.value);
  return groups.map((g) => buildGroupView(g, showOfficial.value));
});

function selectPlatform(seg: string) {
  platform.value = seg;
  activeGroupId.value = "all";
}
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
.plaza-tag {
  @apply rounded-full px-3.5 py-1.5 text-sm font-medium transition-all duration-200 active:scale-95;
}
.plaza-tag-sm {
  @apply px-3 py-1 text-xs;
}
.plaza-tag-on {
  @apply bg-primary-600 text-white shadow-sm shadow-primary-500/25 dark:bg-primary-500;
  color: var(--color-primary-600-contrast);
}
.plaza-tag-off {
  @apply border border-gray-200 bg-white text-gray-600 hover:border-primary-300 hover:text-primary-600 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-300 dark:hover:border-primary-700 dark:hover:text-primary-300;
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
