<template>
  <UButton
    type="submit"
    size="xl"
    block
    :disabled="disabled"
    :loading="loading"
    :aria-busy="loading"
    class="min-h-11 whitespace-normal text-center"
  >
    <template #leading>
      <LoadingSpinner v-if="loading" size="sm" class="shrink-0" style="color: inherit" aria-hidden="true" />
      <Icon v-else :name="icon" size="md" class="shrink-0" aria-hidden="true" />
    </template>
    <slot />
  </UButton>
</template>

<script setup lang="ts">
import UButton from '@nuxt/ui/components/Button.vue'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'

defineProps<{
  icon: 'login' | 'userPlus' | 'mail' | 'checkCircle'
  disabled?: boolean
  loading: boolean
}>()
</script>
