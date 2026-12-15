<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import UBadge from "@nuxt/ui/components/Badge.vue";
import UButton from "@nuxt/ui/components/Button.vue";
import Icon from "../Icon.vue";
import Home from "../Home.vue";
import BasicSettings from "./BasicSettings.vue";
import HeroSettings from "./HeroSettings.vue";
import FeatureSettings from "./FeatureSettings.vue";
import ContactSettings from "./ContactSettings.vue";
import PricingSettings from "./PricingSettings.vue";
import FooterSettings from "./FooterSettings.vue";
import { useHomeEditor } from "./useHomeEditor";
import "./editor.css";

const nav = [
  { id: "basics", label: "基础信息", icon: "cog" },
  { id: "hero", label: "首屏", icon: "monitor" },
  { id: "features", label: "功能卡片", icon: "blocks" },
  { id: "contacts", label: "联系方式", icon: "chat" },
  { id: "pricing", label: "价格区", icon: "chart" },
  { id: "footer", label: "页脚", icon: "link" },
  { id: "history", label: "发布历史", icon: "clock" },
] as const;
const section = ref<typeof nav[number]>(nav[0]);
const {
  config, dirty, origin, revision, versions, pending, busy, conflict, error, notice,
  preview, togglePreview, request, upload, thumbnails, closed,
} = useHomeEditor();

const toolbar = ref<HTMLElement>();
const toolbarHeight = ref(64);
let observer: ResizeObserver;
onMounted(() => {
  observer = new ResizeObserver(() => {
    if (toolbar.value) toolbarHeight.value = toolbar.value.offsetHeight;
  });
  observer.observe(toolbar.value!);
});
onBeforeUnmount(() => observer.disconnect());

function selectSection(item: typeof nav[number]) {
  section.value = item;
  if (window.scrollY) window.scrollTo({ top: 0, behavior: "instant" });
}
async function restore(id: number) {
  if (await request("restore", id)) selectSection(nav[0]);
}

let editorScroll = 0;
async function showPreview() {
  if (!preview.value) editorScroll = window.scrollY;
  await togglePreview();
  await nextTick();
  const top = preview.value ? 0 : editorScroll;
  if (window.scrollY !== top) window.scrollTo({ top, behavior: "instant" });
}
</script>

<template>
  <div class="sources-console home-editor" :style="{ '--editor-toolbar-height': toolbarHeight + 'px' }">
    <header ref="toolbar" class="editor-toolbar">
      <div class="editor-wrap editor-actions">
        <h1>首页内容管理</h1>
        <UBadge
          v-if="config"
          :color="dirty ? 'warning' : 'success'"
          variant="soft"
          role="status"
          :class="dirty ? 'text-amber-800 dark:text-amber-300' : 'text-emerald-800 dark:text-emerald-300'"
        >
          {{ dirty ? "未保存" : "已保存" }}
        </UBadge>
        <div class="editor-buttons">
          <UButton color="neutral" variant="ghost" :disabled="busy || !config" @click="showPreview">
            <Icon :name="preview ? 'edit' : 'eye'" size="sm" aria-hidden="true" />
            {{ preview ? "返回编辑" : "预览草稿" }}
          </UButton>
          <UButton color="neutral" variant="outline" :disabled="busy || !dirty || conflict" @click="request('draft')">
            {{ pending === "draft" ? "保存中…" : "保存草稿" }}
          </UButton>
          <UButton :disabled="busy || !config || dirty || conflict" @click="request('publish')">
            {{ pending === "publish" ? "发布中…" : "发布已保存草稿" }}
          </UButton>
        </div>
      </div>
      <div v-if="conflict" class="editor-wrap editor-message editor-error" role="alert">
        内容已被另一位管理员修改。请先复制需要保留的修改，再重新载入。
        <UButton size="sm" variant="outline" color="neutral" :disabled="busy" @click="request()">重新载入</UButton>
      </div>
      <div v-if="error" class="editor-wrap editor-message editor-error" role="alert">
        {{ error }}
        <UButton v-if="!config && !closed" size="sm" variant="outline" color="neutral" :disabled="busy" @click="request()">
          重试
        </UButton>
      </div>
      <p v-else-if="pending === 'upload' || pending === 'preview'" class="editor-wrap editor-message" role="status">
        {{ pending === "upload" ? "正在上传图片…" : "正在加载预览…" }}
      </p>
      <p v-else-if="!conflict && (dirty || notice)" class="editor-wrap editor-message" role="status">
        {{ dirty ? "有未保存修改，请先保存草稿再发布。" : notice }}
      </p>
    </header>

    <p v-if="!config && pending === 'load'" class="editor-wrap editor-message" role="status">正在加载草稿…</p>
    <div v-if="config" v-show="!preview" class="editor-wrap editor-layout">
      <nav aria-label="首页内容分区" class="editor-nav">
        <UButton
          v-for="item in nav"
          :key="item.id"
          variant="ghost"
          color="neutral"
          :aria-current="section.id === item.id ? 'page' : undefined"
          @click="selectSection(item)"
        >
          <Icon :name="item.icon" size="sm" aria-hidden="true" />
          {{ item.label }}
        </UButton>
      </nav>

      <main class="editor-panel" :aria-busy="busy">
        <h2>{{ section.label }}</h2>
        <fieldset :disabled="busy" :inert="busy">
          <KeepAlive>
            <BasicSettings v-if="section.id === 'basics'" v-model="config" :thumbnails="thumbnails" :upload="upload" />
            <HeroSettings v-else-if="section.id === 'hero'" v-model="config.brand" />
            <FeatureSettings v-else-if="section.id === 'features'" v-model="config.brand.features" />
            <ContactSettings v-else-if="section.id === 'contacts'" v-model="config.brand.contacts" :thumbnails="thumbnails" :upload="upload" />
            <PricingSettings v-else-if="section.id === 'pricing'" v-model="config.brand" />
            <FooterSettings v-else-if="section.id === 'footer'" v-model="config.brand.footer_groups" />
          </KeepAlive>
          <section v-if="section.id === 'history'" class="editor-stack">
            <p>恢复会将历史版本写入草稿，发布后才会更新公开首页。</p>
            <div class="editor-table">
              <table aria-label="发布历史">
                <thead><tr><th>版本</th><th>发布时间</th><th>操作</th></tr></thead>
                <tbody>
                  <tr v-for="version in versions" :key="version.id">
                    <td>#{{ version.id }}</td>
                    <td>{{ version.published_by ? version.published_at + " · 管理员 " + version.published_by : "初始导入内容" }}</td>
                    <td>
                      <UButton color="neutral" variant="outline" size="sm" :disabled="busy || conflict" @click="restore(version.id)">
                        恢复为草稿
                      </UButton>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </fieldset>
      </main>
    </div>

    <Home v-if="preview" :key="revision" class="editor-preview" :config="preview" :main-origin="origin" />
  </div>
</template>
