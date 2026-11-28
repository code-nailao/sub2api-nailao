<!-- 单个价格单元格：实付价为主，官方参考价（开关打开时）与缓存附加档位为次。 -->
<template>
  <div class="flex flex-col items-end leading-tight">
    <span class="text-gray-900 dark:text-white">{{ paid }}</span>
    <span v-if="extra" class="mt-0.5 text-[10px] text-gray-400 dark:text-dark-500">{{ extra }}</span>
    <span v-if="official" class="mt-0.5 text-[10px] text-gray-400 line-through dark:text-dark-500">{{ official }}</span>
  </div>
</template>

<script setup lang="ts">
defineProps<{ paid: string; official?: string | null; extra?: string }>();
</script>
