<script setup lang="ts">
import { ref } from "vue";
import UButton from "@nuxt/ui/components/Button.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import type { UploadImage } from "./useHomeEditor";

const props = defineProps<{ label: string; prefix?: string; thumbnail?: string; upload: UploadImage }>();
const path = defineModel<string>({ required: true });
const picker = ref<HTMLInputElement>();

async function choose() {
  const input = picker.value;
  const file = input?.files?.[0];
  if (!input || !file) return;
  input.value = "";
  const uploaded = await props.upload(file);
  if (uploaded) path.value = uploaded;
}
</script>

<template>
  <div class="editor-image">
    <label class="editor-field">
      {{ label }}
      <UInput v-model="path" :aria-label="(prefix || '') + label + '地址'" placeholder="图片地址" />
    </label>
    <img v-if="thumbnail" :src="thumbnail" :alt="label" />
    <input
      ref="picker"
      type="file"
      accept="image/png,image/jpeg"
      hidden
      :aria-label="(prefix || '') + '上传' + label"
      @change="choose"
    />
    <UButton color="neutral" variant="outline" :aria-label="(prefix || '') + '上传' + label" @click="picker?.click()">
      上传
    </UButton>
  </div>
</template>
