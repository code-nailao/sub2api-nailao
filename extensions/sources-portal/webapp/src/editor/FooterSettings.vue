<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import type { HomeConfig } from "../types";
import SortableList from "./SortableList.vue";

const groups = defineModel<HomeConfig["brand"]["footer_groups"]>({ required: true });
</script>

<template>
  <div class="editor-stack">
    <div class="editor-row">
      <small>可拖动同一分组内的链接排序。</small>
      <UButton color="neutral" variant="outline" @click="groups.push({ title: '', links: [] })">添加分组</UButton>
    </div>
    <section v-for="(group, i) in groups" :key="i" class="editor-block">
      <div class="editor-row editor-footer-header">
        <UInput v-model="group.title" class="min-w-0 flex-1" placeholder="分组标题" :aria-label="`页脚分组${i + 1}标题`" />
        <UButton color="neutral" variant="outline" size="sm" @click="group.links.push({ label: '', url: '' })">添加链接</UButton>
        <UButton color="error" variant="ghost" size="sm" @click="groups.splice(i, 1)">移除分组</UButton>
      </div>
      <SortableList v-model="group.links" v-slot="{ item, index }" :label="`分组${i + 1}链接`">
        <div class="editor-grid">
          <UInput v-model="item.label" placeholder="文案" :aria-label="`分组${i + 1}链接${index + 1}文案`" />
          <UInput v-model="item.url" placeholder="链接" :aria-label="`分组${i + 1}链接${index + 1}地址`" />
        </div>
      </SortableList>
    </section>
  </div>
</template>
