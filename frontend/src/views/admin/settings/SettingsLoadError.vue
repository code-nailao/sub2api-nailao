<template>
  <div role="alert" class="flex flex-wrap items-center gap-3 px-4 py-3 text-sm">
    <span class="text-red-600 dark:text-red-400">{{ t("admin.settings.failedToLoad") }}</span>
    <UButton type="button" color="neutral" variant="outline" @click="$emit('retry')">
      {{ localText("重试", "Retry") }}
    </UButton>
  </div>
</template>

<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { useSettingsText } from "./useSettingsPage";

defineEmits<{ retry: [] }>();
const { t, localText } = useSettingsText();
</script>
