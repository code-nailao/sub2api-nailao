<template>
  <div>
    <button
      type="button"
      data-test="key-more-settings-toggle"
      :aria-expanded="open"
      aria-controls="key-more-settings-panel"
      class="flex w-full items-center gap-2 py-2 text-left text-sm font-medium text-gray-700 transition-colors hover:text-gray-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 dark:text-gray-200 dark:hover:text-white"
      @click="open = !open"
    >
      <Icon
        name="chevronDown"
        size="sm"
        class="text-gray-400 motion-safe:transition-transform"
        :class="{ 'rotate-180': open }"
        aria-hidden="true"
      />
      {{ t('keys.moreSettings') }}
    </button>
    <Transition
      :css="false"
      @enter="enter"
      @leave="collapseHeight"
      @enter-cancelled="cancelDisclosure"
      @leave-cancelled="cancelDisclosure"
    >
      <div
        v-show="open"
        id="key-more-settings-panel"
        ref="panel"
        @invalid.capture="revealInvalidField"
      >
        <div class="space-y-5 pt-3"><slot /></div>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { expandHeight, collapseHeight, cancelDisclosure, disposeDisclosure } from './disclosureMotion'

const open = defineModel<boolean>({ required: true })
const { t } = useI18n()
const panel = ref<HTMLElement | null>(null)
let revealImmediately = false

function enter(element: Element, done: () => void) {
  if (revealImmediately) {
    revealImmediately = false
    disposeDisclosure(element)
    done()
    return
  }
  expandHeight(element, done)
}

onBeforeUnmount(() => {
  if (panel.value) disposeDisclosure(panel.value)
})

const revealInvalidField = async (event: Event) => {
  if (open.value || !(event.target instanceof HTMLElement)) return
  const field = event.target
  revealImmediately = true
  open.value = true
  await nextTick()
  field.focus()
}
</script>
