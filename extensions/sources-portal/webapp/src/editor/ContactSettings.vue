<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import type { HomeConfig } from "../types";
import SortableList from "./SortableList.vue";
import ImageField from "./ImageField.vue";
import type { UploadImage } from "./useHomeEditor";

defineProps<{ thumbnails: Record<string, string>; upload: UploadImage }>();
const contacts = defineModel<HomeConfig["brand"]["contacts"]>({ required: true });
const images = [
  { key: "logo", label: "图标" },
  { key: "qr_image", label: "二维码图片" },
] as const;
function addContact() {
  contacts.value.push({ name: "", account: "", logo: "", qr_image: "", url: "" });
}
</script>

<template>
  <div>
    <div class="editor-row">
      <small>拖动手柄排序，图片支持 2 MB 以内的 PNG / JPEG。</small>
      <UButton color="neutral" variant="outline" @click="addContact">添加联系方式</UButton>
    </div>
    <SortableList v-model="contacts" v-slot="{ item, index }" label="联系方式">
      <div class="editor-grid editor-contact">
        <UInput v-model="item.name" placeholder="名称" :aria-label="`联系方式${index + 1}名称`" />
        <UInput v-model="item.account" placeholder="联系账号" :aria-label="`联系方式${index + 1}账号`" />
        <UInput v-model="item.url" placeholder="链接" :aria-label="`联系方式${index + 1}链接`" />
      </div>
      <div class="editor-grid">
        <ImageField
          v-for="image in images"
          :key="image.key"
          v-model="item[image.key]"
          :label="image.label"
          :prefix="`联系方式${index + 1}`"
          :thumbnail="thumbnails[item[image.key]]"
          :upload="upload"
        />
      </div>
    </SortableList>
  </div>
</template>
