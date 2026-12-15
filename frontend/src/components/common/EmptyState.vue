<template>
  <UEmpty
    :as="{ title: 'h3' }"
    :title="displayTitle"
    :description="description"
    variant="naked"
    class="empty-state gap-6 px-4 py-12 sm:px-4 sm:py-12 lg:px-4 lg:py-12"
    :ui="{
      header: 'gap-0',
      title: 'empty-state-title text-lg',
      description: 'empty-state-description'
    }"
  >
    <template #leading>
      <div class="mb-5 flex size-20 items-center justify-center rounded-[var(--su-panel-radius)] bg-elevated">
        <slot name="icon">
          <component v-if="icon" :is="icon" class="empty-state-icon mb-0 size-10 text-muted" aria-hidden="true" />
          <Icon v-else name="inbox" size="xl" class="empty-state-icon mb-0 size-10 text-muted" aria-hidden="true" />
        </slot>
      </div>
    </template>
    <template v-if="actionText || $slots.action" #actions>
      <slot name="action">
        <UButton
          v-if="actionText"
          type="button"
          :to="actionTo"
          @click="!actionTo && $emit('action')"
        >
          <Icon v-if="actionIcon" name="plus" size="md" aria-hidden="true" />
          {{ actionText }}
        </UButton>
      </slot>
    </template>
  </UEmpty>
</template>

<script setup lang="ts">
import { computed, type Component } from 'vue'
import { useI18n } from 'vue-i18n'
import UButton from '@nuxt/ui/components/Button.vue'
import UEmpty from '@nuxt/ui/components/Empty.vue'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()

interface Props {
  icon?: Component | string
  title?: string
  description?: string
  actionText?: string
  actionTo?: string | object
  actionIcon?: boolean
  message?: string
}

const props = withDefaults(defineProps<Props>(), {
  description: '',
  actionIcon: true
})

const displayTitle = computed(() => props.title || t('common.noData'))

defineEmits(['action'])
</script>
