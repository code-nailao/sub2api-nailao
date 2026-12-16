<template>
  <!-- 高峰时段倍率配置（仅订阅类型分组） -->
  <div v-if="form.subscription_type === 'subscription'" class="border-t pt-4">
    <div class="mb-4 grid grid-cols-1 gap-3 md:grid-cols-2">
      <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
        <input
          v-model="form.peak_rate_enabled"
          type="checkbox"
          class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
        />
        <span>{{ t("admin.groups.peakRate.enable") }}</span>
      </label>
    </div>
    <div
      v-if="form.peak_rate_enabled"
      class="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-3"
    >
      <div>
        <label class="input-label">{{ t("admin.groups.peakRate.peakStart") }}</label>
        <input
          v-model="form.peak_start"
          type="time"
          class="input"
        />
      </div>
      <div>
        <label class="input-label">{{ t("admin.groups.peakRate.peakEnd") }}</label>
        <input
          v-model="form.peak_end"
          type="time"
          class="input"
        />
      </div>
      <div>
        <label class="input-label">{{ t("admin.groups.peakRate.peakMultiplier") }}</label>
        <input
          v-model.number="form.peak_rate_multiplier"
          type="number"
          step="0.001"
          min="0"
          class="input"
          placeholder="1"
          :title="t('admin.groups.peakRate.multiplierHint')"
        />
      </div>
    </div>
  </div>

  <!-- 分组利润控制（五个平台 token 请求） -->
  <div v-if="isProfitControlPlatform(platform)" class="border-t pt-4">
    <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
      <input
        v-model="form.profit_control_enabled"
        type="checkbox"
        class="rounded border-gray-300 text-blue-600 focus:ring-blue-500"
      />
      <span>{{ t("admin.groups.profitControl.enable") }}</span>
    </label>
    <p class="mb-3 mt-1.5 text-xs text-gray-500 dark:text-gray-400">
      {{
        form.profit_control_enabled
          ? t("admin.groups.profitControl.enabledHint")
          : t("admin.groups.profitControl.disabledHint")
      }}
    </p>
    <div
      v-if="form.profit_control_enabled"
      class="mb-3 grid grid-cols-1 gap-3 sm:grid-cols-2"
    >
      <div>
        <label class="input-label">{{ t("admin.groups.profitControl.minMargin") }}</label>
        <input
          v-model.number="form.profit_min_margin_percent"
          type="number"
          step="0.1"
          min="0"
          max="99.99"
          class="input"
          placeholder="0"
          :title="t('admin.groups.profitControl.minMarginHint')"
        />
      </div>
      <div>
        <label class="input-label">{{ t("admin.groups.profitControl.safetyBuffer") }}</label>
        <input
          v-model.number="form.profit_safety_buffer_percent"
          type="number"
          step="0.1"
          min="0"
          max="99.99"
          class="input"
          placeholder="0"
          :title="t('admin.groups.profitControl.safetyBufferHint')"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { GroupPlatform } from '@/types'
import { isProfitControlPlatform } from '@/views/admin/groupsProfitControl'
import type { GroupPricing } from './groupPricing'

defineProps<{ platform: GroupPlatform }>()
const form = defineModel<GroupPricing>({ required: true })
const { t } = useI18n()
</script>
