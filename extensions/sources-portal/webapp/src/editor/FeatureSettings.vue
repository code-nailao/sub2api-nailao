<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import UTextarea from "@nuxt/ui/components/Textarea.vue";
import type { HomeConfig } from "../types";
import Icon from "../Icon.vue";
import SortableList from "./SortableList.vue";

const features = defineModel<HomeConfig["brand"]["features"]>({ required: true });
const icons = ["zap", "route", "pie-chart", "blocks"] as const;
</script>

<template>
  <div>
    <div class="editor-row">
      <small>拖动手柄或按 Alt + ↑ / ↓ 排序</small>
      <UButton color="neutral" variant="outline" @click="features.push({ icon: 'zap', title: '', description: '' })">
        添加卡片
      </UButton>
    </div>
    <SortableList v-model="features" v-slot="{ item, index }" label="卡片">
      <div class="editor-grid editor-feature">
        <label class="editor-field">
          图标
          <span class="flex items-center gap-2">
            <Icon :name="item.icon" aria-hidden="true" />
            <select v-model="item.icon" :aria-label="`卡片${index + 1}图标`">
              <option v-for="icon in icons" :key="icon" :value="icon">{{ icon }}</option>
            </select>
          </span>
        </label>
        <label class="editor-field">
          标题
          <UInput v-model="item.title" :aria-label="`卡片${index + 1}标题`" />
        </label>
        <label class="editor-field col-span-full">
          说明
          <UTextarea v-model="item.description" :rows="2" :aria-label="`卡片${index + 1}说明`" />
        </label>
      </div>
    </SortableList>
  </div>
</template>
