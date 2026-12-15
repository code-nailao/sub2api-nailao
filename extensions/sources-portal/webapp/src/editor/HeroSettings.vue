<script setup lang="ts">
import UBadge from "@nuxt/ui/components/Badge.vue";
import UButton from "@nuxt/ui/components/Button.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import UTextarea from "@nuxt/ui/components/Textarea.vue";
import type { HomeConfig } from "../types";

const brand = defineModel<HomeConfig["brand"]>({ required: true });
const actions = [
  { key: "primary_cta_label", label: "主按钮文案", required: true },
  { key: "primary_cta_url", label: "主按钮链接", required: true },
  { key: "secondary_cta_label", label: "次按钮文案", required: false },
  { key: "secondary_cta_url", label: "次按钮链接", required: false },
] as const;
</script>

<template>
  <div class="editor-stack">
    <div class="editor-grid">
      <label class="editor-field">
        首屏提示徽标
        <UInput v-model="brand.hero_badge" aria-label="首屏提示徽标" />
      </label>
      <label class="editor-field">
        <span>主标题 <span v-if="!brand.hero_title.trim()" class="editor-error">· 必填</span></span>
        <UInput v-model="brand.hero_title" aria-label="主标题" required :aria-invalid="!brand.hero_title.trim()" />
      </label>
      <label class="editor-field col-span-full">
        副标题
        <UTextarea v-model="brand.hero_subtitle" :rows="2" aria-label="副标题" />
      </label>
    </div>
    <div class="editor-block editor-grid">
      <label v-for="action in actions" :key="action.key" class="editor-field">
        <span>
          {{ action.label }}
          <span v-if="action.required && !brand[action.key].trim()" class="editor-error">· 必填</span>
        </span>
        <UInput
          v-model="brand[action.key]"
          :aria-label="action.label"
          :required="action.required"
          :aria-invalid="action.required && !brand[action.key].trim()"
        />
      </label>
    </div>
    <section class="editor-block">
      <div class="editor-row">
        <h3>滚动亮点 <UBadge color="neutral" variant="soft">{{ brand.highlights.length }}</UBadge></h3>
        <UButton color="neutral" variant="outline" size="sm" @click="brand.highlights.push({ label: '' })">
          添加一项
        </UButton>
      </div>
      <div v-for="(item, index) in brand.highlights" :key="index" class="editor-row">
        <UInput v-model="item.label" class="min-w-0 flex-1" :aria-label="`亮点${index + 1}`" />
        <UButton color="error" variant="ghost" size="sm" @click="brand.highlights.splice(index, 1)">移除</UButton>
      </div>
    </section>
  </div>
</template>
