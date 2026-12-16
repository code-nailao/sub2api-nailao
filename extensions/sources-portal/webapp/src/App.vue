<script setup lang="ts">
import { onMounted, ref, shallowRef, type Component } from "vue";
import "../../internal/portal/web/session.js";
import Home from "./Home.vue";
import type { HomeConfig } from "./types";

const admin = location.pathname === "/admin/home";
const HomeEditor = shallowRef<Component>();
const config = ref<HomeConfig>();
const origin = ref("");
const error = ref("");

async function load() {
  error.value = "";
  const skeleton = document.getElementById("home-skeleton");
  if (skeleton) skeleton.hidden = false;
  try {
    // The public route never needs the editor controls or drag-and-drop code.
    if (admin) {
      HomeEditor.value = (await import("./editor/HomeEditor.vue")).default;
      return;
    }
    const response = await fetch("/public/home", {
      credentials: "omit",
      signal: AbortSignal.timeout?.(15000),
    });
    if (!response.ok) throw Error("首页配置不可用");
    const data = await response.json();
    const brand = data?.config?.brand;
    if (
      typeof brand?.hero_title !== "string" ||
      !brand.sections || !brand.announcement || !brand.pricing_table ||
      !Array.isArray(brand.contacts) || !data.main_origin
    ) throw Error("首页配置不可用");
    config.value = data.config;
    origin.value = data.main_origin;
    skeleton?.remove();
  } catch {
    if (skeleton) skeleton.hidden = true;
    error.value = admin ? "编辑器暂时无法加载，请重试。" : "首页暂时无法加载，请稍后重试。";
  }
}

onMounted(load);
</script>

<template>
  <component :is="HomeEditor" v-if="HomeEditor" />
  <Home v-else-if="config" class="home-ready" :config="config" :main-origin="origin" />
  <div v-else-if="error" role="alert" class="home-surface home-failure">
    {{ error }}
    <button type="button" class="home-retry" @click="load">重试</button>
  </div>
  <div v-else-if="admin" role="status" class="sources-console home-surface home-failure">
    正在打开首页内容管理…
  </div>
  <!-- 等待公开配置期间保留 index.html 的首屏，避免挂载时重绘。 -->
</template>
