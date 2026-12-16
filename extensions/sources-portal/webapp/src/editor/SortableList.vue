<script setup lang="ts" generic="T extends object">
import UButton from "@nuxt/ui/components/Button.vue";
import { VueDraggable } from "vue-draggable-plus";
import Icon from "../Icon.vue";

const items = defineModel<T[]>({ required: true });
defineProps<{ label: string }>();
const animation = window.matchMedia("(prefers-reduced-motion: reduce)").matches ? 0 : 150;

// Keep input focus with its item without serializing UI-only keys in the draft.
const keys = new WeakMap<T, number>();
let nextKey = 0;
function itemKey(item: T) {
  if (!keys.has(item)) keys.set(item, ++nextKey);
  return keys.get(item);
}

function move(index: number, step: number) {
  const target = index + step;
  if (target < 0 || target >= items.value.length) return;
  const [item] = items.value.splice(index, 1);
  items.value.splice(target, 0, item);
}
</script>

<template>
  <VueDraggable
    v-model="items"
    class="editor-sortable"
    handle=".drag-handle"
    :animation="animation"
    ghost-class="editor-ghost"
  >
    <div v-for="(item, index) in items" :key="itemKey(item)" class="editor-item">
      <button
        class="drag-handle"
        type="button"
        title="拖动排序，或按 Alt + ↑ / ↓"
        :aria-label="`拖动排序，${label}第 ${index + 1} 项`"
        aria-keyshortcuts="Alt+ArrowUp Alt+ArrowDown"
        @keydown.alt.up.prevent="move(index, -1)"
        @keydown.alt.down.prevent="move(index, 1)"
      >
        <Icon name="arrowsUpDown" size="sm" aria-hidden="true" />
      </button>
      <div class="editor-item-fields">
        <slot :item="item" :index="index" />
      </div>
      <UButton
        color="error"
        variant="ghost"
        size="sm"
        :aria-label="`移除${label}${index + 1}`"
        @click="items.splice(index, 1)"
      >
        移除
      </UButton>
    </div>
  </VueDraggable>
</template>
