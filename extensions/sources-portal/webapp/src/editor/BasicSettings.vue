<script setup lang="ts">
import UInput from "@nuxt/ui/components/Input.vue";
import type { HomeConfig } from "../types";
import Toggle from "../Toggle.vue";
import ImageField from "./ImageField.vue";
import type { UploadImage } from "./useHomeEditor";

defineProps<{ thumbnails: Record<string, string>; upload: UploadImage }>();
const config = defineModel<HomeConfig>({ required: true });
const logos = [
  { key: "logo_light", label: "浅色 Logo" },
  { key: "logo_dark", label: "深色 Logo" },
] as const;
const sections = [
  { key: "features", label: "功能卡片区" },
  { key: "pricing", label: "价格区" },
  { key: "contacts", label: "联系方式区" },
] as const;
</script>

<template>
  <div class="editor-stack">
    <div class="editor-grid">
      <label class="editor-field">
        <span>站点名称 <span v-if="!config.site_name.trim()" class="editor-error">· 必填</span></span>
        <UInput v-model="config.site_name" aria-label="站点名称" required :aria-invalid="!config.site_name.trim()" />
      </label>
      <label class="editor-field">
        文档地址
        <UInput v-model="config.doc_url" aria-label="文档地址" />
      </label>
      <label class="editor-field">
        服务状态地址
        <UInput v-model="config.status_url" aria-label="服务状态地址" placeholder="/monitor" />
        <small>可填站内路径、页内锚点或 HTTPS 地址。留空跳转到首页服务区。</small>
      </label>
      <label class="editor-field">
        站内福利中心路径
        <UInput v-model="config.welfare_path" aria-label="站内福利中心路径" />
      </label>
    </div>
    <section class="editor-block">
      <h3>站点标识</h3>
      <div class="editor-grid">
        <ImageField
          v-for="logo in logos"
          :key="logo.key"
          v-model="config[logo.key]"
          :label="logo.label"
          :thumbnail="thumbnails[config[logo.key]]"
          :upload="upload"
        />
      </div>
      <small>可填写图片地址，或上传 2 MB 以内、最长边不超过 2048 像素的 PNG / JPEG 图片。</small>
    </section>
    <section class="editor-block">
      <h3>显示区域</h3>
      <div class="editor-switches">
        <label v-for="item in sections" :key="item.key">
          {{ item.label }}
          <Toggle v-model="config.brand.sections[item.key]" :aria-label="item.label" />
        </label>
      </div>
    </section>
    <section class="editor-block">
      <label class="editor-row">
        <span class="font-semibold">顶部公告</span>
        <Toggle v-model="config.brand.announcement.enabled" aria-label="顶部公告" />
      </label>
      <UInput v-model="config.brand.announcement.text" aria-label="公告正文" placeholder="公告正文" />
    </section>
  </div>
</template>
