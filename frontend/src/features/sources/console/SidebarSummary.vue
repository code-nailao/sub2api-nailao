<script lang="ts">
// AppLayout remounts during navigation. Continue a click on the same card only.
let lastPress: { to: string; at: number } | undefined
</script>

<script setup lang="ts">
import { ref } from 'vue'
import BalanceLights from './BalanceLights.vue'

const props = defineProps<{ to?: string; title: string }>()
const emit = defineEmits<{ navigate: [path: string] }>()
const feedbackDuration = 760
const press = ref(0)
const elapsed = ref(lastPress && lastPress.to === props.to ? performance.now() - lastPress.at : feedbackDuration)

function activate() {
  if (!props.to) return
  lastPress = { to: props.to, at: performance.now() }
  press.value++
  elapsed.value = 0
  emit('navigate', props.to)
}
</script>

<template>
  <component
    :is="to ? 'router-link' : 'div'"
    v-bind="to ? { to, title } : {}"
    class="console-balance"
    :class="{ 'balance-feedback': to && elapsed < feedbackDuration }"
    :style="elapsed < feedbackDuration ? { '--pulse-duration': `${feedbackDuration}ms`, '--pulse-delay': `${-elapsed}ms` } : undefined"
    @click="activate"
  >
    <span v-if="to" class="sr-only">{{ title }}</span>
    <BalanceLights v-if="to" placement="sidebar" :pressed="elapsed < feedbackDuration" />
    <span v-if="to && elapsed < feedbackDuration" :key="press" class="balance-flash" aria-hidden="true"
      @animationend.self="elapsed = feedbackDuration" @animationcancel.self="elapsed = feedbackDuration" />
    <dl><slot /></dl>
  </component>
</template>
