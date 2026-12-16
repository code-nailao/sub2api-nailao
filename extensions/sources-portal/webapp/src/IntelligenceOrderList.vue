<script setup lang="ts">
import { nextTick } from 'vue'
import { VueDraggable, type DraggableEvent } from 'vue-draggable-plus'
import type { MonitorOrder } from './intelligence-types'

const props = defineProps<{ disabled: boolean }>()
const plans = defineModel<MonitorOrder['plans']>({ required: true })
const dragging = defineModel<boolean>('dragging', { required: true })
const emit = defineEmits<{ notice: [message: string] }>()
const animation = matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 200

function announce(index: number) {
  const plan = plans.value[index]
  if (plan) emit('notice', plan.name + ' 已移至第 ' + (index + 1) + ' 位，保存后生效。')
}

function move(index: number, target: number) {
  if (props.disabled || dragging.value || target < 0 || target >= plans.value.length || index === target) return
  const [plan] = plans.value.splice(index, 1)
  plans.value.splice(target, 0, plan)
  announce(target)
}

async function finishDrag(event: DraggableEvent) {
  dragging.value = false
  await nextTick()
  if (event.newIndex !== undefined && event.newIndex !== event.oldIndex) announce(event.newIndex)
}
</script>

<template>
  <VueDraggable
    v-model="plans"
    tag="ol"
    class="order-list"
    aria-label="检测分组顺序"
    :animation="animation"
    :disabled="disabled"
    handle=".order-handle"
    ghost-class="order-row-ghost"
    chosen-class="order-row-chosen"
    :scroll-sensitivity="60"
    :scroll-speed="12"
    @start="dragging = true"
    @end="finishDrag"
  >
    <li v-for="(plan, index) in plans" :key="plan.id" :data-plan-id="plan.id" class="order-row">
      <button
        type="button"
        class="order-handle"
        :aria-label="'拖动 ' + plan.name"
        aria-describedby="order-help"
        :disabled="disabled"
        @keydown.alt.up.prevent="move(index, index - 1)"
        @keydown.alt.down.prevent="move(index, index + 1)"
      >
        <svg aria-hidden="true"><use href="#it-grip"/></svg>
      </button>
      <strong>{{ plan.name }}</strong>
      <select
        class="order-position-select"
        :aria-label="'设置 ' + plan.name + ' 的位置'"
        :value="index"
        :disabled="disabled || dragging"
        @change="move(index, Number(($event.target as HTMLSelectElement).value))"
      >
        <option v-for="(_, position) in plans" :key="position" :value="position">第 {{ position + 1 }} 位</option>
      </select>
    </li>
  </VueDraggable>
</template>
