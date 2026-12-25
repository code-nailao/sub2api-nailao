<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'
import { useStepUp } from '@/composables/useStepUp'
import AutomationPolicies from './AutomationPolicies.vue'
import AutomationSchedules from './AutomationSchedules.vue'
import AutomationAudit from './AutomationAudit.vue'
import { useAutomationText } from './messages'

const tabs = ['policies', 'schedules', 'audit'] as const
const tab = ref<typeof tabs[number]>('policies')
const stepUp = useStepUp()
const { label } = useAutomationText()
onBeforeUnmount(stepUp.onCancel)
</script>

<template>
  <AppLayout>
    <div class="min-w-0 space-y-4">
      <h1 class="text-2xl font-bold tracking-tight text-highlighted">{{ label('title') }}</h1>
      <nav :aria-label="label('title')" class="inline-flex max-w-full flex-wrap gap-1 rounded-lg bg-elevated p-1">
        <button v-for="item in tabs" :key="item" type="button" :aria-current="item === tab ? 'page' : undefined"
          class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
          :class="item === tab ? 'bg-default text-primary-700 shadow-sm dark:text-primary-300' : 'text-muted hover:text-highlighted'"
          @click="tab = item">{{ label(item) }}</button>
      </nav>
      <KeepAlive>
        <AutomationPolicies v-if="tab === 'policies'" :step-up="stepUp" />
        <AutomationSchedules v-else-if="tab === 'schedules'" :step-up="stepUp" />
        <AutomationAudit v-else />
      </KeepAlive>
      <TotpStepUpDialog :controller="stepUp" />
    </div>
  </AppLayout>
</template>
