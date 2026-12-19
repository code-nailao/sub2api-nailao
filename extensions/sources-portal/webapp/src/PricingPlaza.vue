<!-- 首页只负责匿名目录和静态回退。 -->
<template>
  <div>
    <!-- loading -->
    <div v-if="state === 'loading'" class="plaza-skeleton card border-default bg-default p-6" role="status" aria-label="正在加载模型价格">
      <div class="h-5 w-40 animate-pulse rounded bg-accented"></div>
      <div class="mt-4 space-y-3">
        <div v-for="i in 4" :key="i" class="h-10 animate-pulse rounded-lg bg-elevated"></div>
      </div>
    </div>

    <!-- fallback (unavailable or invalid response) -->
    <slot v-else-if="state === 'fallback'" name="fallback" />

    <!-- ready -->
    <div v-else>
      <p v-if="copyStatus" role="status" aria-live="polite" class="mb-3 text-sm text-muted">{{ copyStatus }}</p>
      <ModelPlaza
        :response="data"
        :public-settings="publicSettings"
        :server-utc-offset="serverUtcOffset"
        initial-scope="recommended"
        @copy-model="copyModel"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";
import ModelPlaza from "../../../sources-ui/model-plaza/ModelPlaza.vue";
import { unwrapPlaza, type PlazaData } from "./plaza";

type State = "loading" | "ready" | "fallback";
const state = ref<State>("loading");
const data = ref<PlazaData | null>(null);
const publicSettings = ref<unknown>(null);
const serverUtcOffset = ref<string>();
const copyStatus = ref("");
let copyAttempt = 0;
const controller = new AbortController();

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

async function fetchPlaza() {
  try {
    const res = await fetch("/api/v1/model-plaza", { credentials: "omit", signal: controller.signal });
    if (!res.ok) throw new Error(`status ${res.status}`);
    const parsed = unwrapPlaza(await res.json());
    // 准入过滤后可能没有可见分组，空数组交给共享广场显示空状态。
    if (!parsed) {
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

async function fetchPublicSettings() {
  // Older backends do not send this field; then every group is shown, as before.
  try {
    const res = await fetch("/api/v1/settings/public", { credentials: "omit", signal: controller.signal });
    if (!res.ok) return;
    const body = await res.json();
    const payload = body && typeof body === "object" && "data" in body ? body.data : body;
    publicSettings.value = payload;
    if (typeof payload?.server_utc_offset === "string") serverUtcOffset.value = payload.server_utc_offset;
  } catch {
    // Settings unavailable: keep the full list.
  }
}

onMounted(() => {
  void fetchPublicSettings();
  void fetchPlaza();
});
onBeforeUnmount(() => controller.abort());
</script>
