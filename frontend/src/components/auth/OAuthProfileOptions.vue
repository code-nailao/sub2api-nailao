<template>
  <div role="group" :aria-labelledby="titleId" class="min-w-0 space-y-3 rounded-[var(--su-panel-radius)] border border-default bg-muted p-3 sm:p-4">
    <div class="space-y-1">
      <p :id="titleId" class="text-sm font-medium text-highlighted">
        {{ t('auth.oauthFlow.profileDetailsTitle', { providerName }) }}
      </p>
      <p class="text-sm leading-5 text-muted">
        {{ t('auth.oauthFlow.profileDetailsDescription', { providerName }) }}
      </p>
    </div>

    <label
      v-if="displayName"
      class="flex cursor-pointer items-start gap-3 rounded-[var(--su-control-radius)] border border-default bg-default p-3 text-sm focus-within:ring-2 focus-within:ring-primary"
    >
      <input v-model="adoptDisplayName" type="checkbox" class="mt-0.5 size-4 shrink-0 accent-primary" />
      <span class="min-w-0 space-y-1">
        <span class="block font-medium text-highlighted">{{ t('auth.oauthFlow.useDisplayName') }}</span>
        <span class="block text-muted [overflow-wrap:anywhere]">{{ displayName }}</span>
      </span>
    </label>

    <label
      v-if="avatarUrl"
      class="flex cursor-pointer items-start gap-3 rounded-[var(--su-control-radius)] border border-default bg-default p-3 text-sm focus-within:ring-2 focus-within:ring-primary"
    >
      <input v-model="adoptAvatar" type="checkbox" class="mt-0.5 size-4 shrink-0 accent-primary" />
      <img
        :src="avatarUrl"
        :alt="t('auth.oauthFlow.avatarAlt', { providerName })"
        class="size-10 shrink-0 rounded-full border border-default object-cover"
      />
      <span class="min-w-0 space-y-1">
        <span class="block font-medium text-highlighted">{{ t('auth.oauthFlow.useAvatar') }}</span>
        <span class="block text-muted [overflow-wrap:anywhere]">{{ avatarUrl }}</span>
      </span>
    </label>
  </div>
</template>

<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'

defineProps<{
  providerName: string
  displayName: string
  avatarUrl: string
}>()

const adoptDisplayName = defineModel<boolean>('adoptDisplayName', { required: true })
const adoptAvatar = defineModel<boolean>('adoptAvatar', { required: true })
const titleId = useId()
const { t } = useI18n()
</script>
