<template>
  <div
    v-if="form.subscription_type !== 'subscription'"
    :data-tour="editing ? undefined : 'group-form-exclusive'"
  >
    <div class="mb-1.5 flex items-center gap-1">
      <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t("admin.groups.form.exclusive") }}
      </label>
      <!-- Help Tooltip -->
      <HelpTooltip width-class="w-72">
        <template #trigger>
          <Icon
            name="questionCircle"
            size="sm"
            :stroke-width="2"
            class="cursor-help text-gray-400 transition-colors hover:text-primary-500 dark:text-gray-500 dark:hover:text-primary-400"
          />
        </template>
        <p class="mb-2 text-xs font-medium">
          {{ t("admin.groups.exclusiveTooltip.title") }}
        </p>
        <p class="mb-2 text-xs leading-relaxed text-gray-300">
          {{ t("admin.groups.exclusiveTooltip.description") }}
        </p>
        <div class="rounded bg-gray-800 p-2 dark:bg-gray-700">
          <p class="text-xs leading-relaxed text-gray-300">
            <span
              class="inline-flex items-center gap-1 text-primary-400"
              ><Icon name="lightbulb" size="xs" />
              {{ t("admin.groups.exclusiveTooltip.example") }}</span
            >
            {{ t("admin.groups.exclusiveTooltip.exampleContent") }}
          </p>
        </div>
      </HelpTooltip>
    </div>
    <div class="flex items-center gap-3">
      <Toggle v-model="exclusive" :aria-label="t('admin.groups.form.exclusive')" />
      <span class="text-sm text-gray-500 dark:text-gray-400">
        {{
          exclusive
            ? t("admin.groups.exclusive")
            : t("admin.groups.public")
        }}
      </span>
    </div>
  </div>
  <div v-if="editing">
    <label class="input-label">{{ t('admin.groups.form.status') }}</label>
    <Select v-model="status" :options="editStatusOptions" />
  </div>
  <!-- Subscription Configuration -->
  <div class="mt-4 border-t pt-4">
    <div>
      <label class="input-label">{{
        t("admin.groups.subscription.type")
      }}</label>
      <Select
        v-model="form.subscription_type"
        :options="subscriptionTypeOptions"
        :aria-label="t('admin.groups.subscription.type')"
        :disabled="editing"
      />
      <p class="input-hint">
        {{ t(editing ? 'admin.groups.subscription.typeNotEditable' : 'admin.groups.subscription.typeHint') }}
      </p>
    </div>

    <!-- Subscription limits (only show when subscription type is selected) -->
    <div
      v-if="form.subscription_type === 'subscription'"
      class="space-y-4 border-l-2 border-primary-200 pl-4 dark:border-primary-800"
    >
      <div v-for="limit in limits" :key="limit.field">
        <label class="input-label" :for="limit.field">{{ t(limit.label) }}</label>
        <input
          :id="limit.field"
          v-model.number="form[limit.field]"
          type="number"
          step="0.01"
          min="0"
          class="input"
          :placeholder="t('admin.groups.subscription.noLimit')"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'
import Toggle from '@/components/common/Toggle.vue'
import Icon from '@/components/icons/Icon.vue'
import type { AdminGroup } from '@/types'
import type { GroupPricing } from './groupPricing'

defineProps<{ editing: boolean }>()
const form = defineModel<GroupPricing>({ required: true })
const exclusive = defineModel<boolean>('exclusive', { required: true })
const status = defineModel<AdminGroup['status']>('status', { required: true })
const { t } = useI18n()

const editStatusOptions = computed(() => [
  { value: 'active', label: t('admin.accounts.status.active') },
  { value: 'inactive', label: t('admin.accounts.status.inactive') },
])

const subscriptionTypeOptions = computed(() => [
  { value: 'standard', label: t('admin.groups.subscription.standard') },
  { value: 'subscription', label: t('admin.groups.subscription.subscription') },
])

const limits = [
  { field: 'daily_limit_usd', label: 'admin.groups.subscription.dailyLimit' },
  { field: 'weekly_limit_usd', label: 'admin.groups.subscription.weeklyLimit' },
  { field: 'monthly_limit_usd', label: 'admin.groups.subscription.monthlyLimit' }
] as const
</script>
