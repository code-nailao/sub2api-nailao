<script setup lang="ts">
import { computed, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import AccountOption from './AccountOption.vue'
import type { OAuthQuota } from './oauthQuota'

defineProps<{ profiles: { id: number; name: string }[] }>()
const settings = defineModel<OAuthQuota>({ required: true })
const { t } = useI18n()
const id = useId()

function field<K extends keyof OAuthQuota>(key: K) {
  return computed({
    get: () => settings.value[key],
    set: (value: OAuthQuota[K]) => { settings.value = { ...settings.value, [key]: value } }
  })
}

const windowCostEnabled = field('windowCostEnabled')
const windowCostLimit = field('windowCostLimit')
const windowCostStickyReserve = field('windowCostStickyReserve')
const sessionLimitEnabled = field('sessionLimitEnabled')
const maxSessions = field('maxSessions')
const sessionIdleTimeout = field('sessionIdleTimeout')
const rpmLimitEnabled = field('rpmLimitEnabled')
const baseRpm = field('baseRpm')
const rpmStrategy = field('rpmStrategy')
const rpmStickyBuffer = field('rpmStickyBuffer')
const userMsgQueueMode = field('userMsgQueueMode')
const tlsFingerprintEnabled = field('tlsFingerprintEnabled')
const tlsFingerprintProfileId = field('tlsFingerprintProfileId')
const sessionIdMaskingEnabled = field('sessionIdMaskingEnabled')
const cacheTTLOverrideEnabled = field('cacheTTLOverrideEnabled')
const cacheTTLOverrideTarget = field('cacheTTLOverrideTarget')
const customBaseUrlEnabled = field('customBaseUrlEnabled')
const customBaseUrl = field('customBaseUrl')

const rpmStrategies = [
  { value: 'tiered', label: 'admin.accounts.quotaControl.rpmLimit.strategyTiered', hint: 'admin.accounts.quotaControl.rpmLimit.strategyTieredHint' },
  { value: 'sticky_exempt', label: 'admin.accounts.quotaControl.rpmLimit.strategyStickyExempt', hint: 'admin.accounts.quotaControl.rpmLimit.strategyStickyExemptHint' }
] as const

const umqModeOptions = computed(() => [
  { value: '', label: t('admin.accounts.quotaControl.rpmLimit.umqModeOff') },
  { value: 'throttle', label: t('admin.accounts.quotaControl.rpmLimit.umqModeThrottle') },
  { value: 'serialize', label: t('admin.accounts.quotaControl.rpmLimit.umqModeSerialize') },
])
</script>

<template>
  <div class="border-t border-gray-200 pt-4 dark:border-dark-600 space-y-4">
    <div class="mb-3">
      <h3 class="input-label mb-0 text-base font-semibold">{{ t('admin.accounts.quotaControl.title') }}</h3>
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.quotaControl.hint') }}</p>
    </div>

    <AccountOption
      v-model="windowCostEnabled"
      :label="t('admin.accounts.quotaControl.windowCost.label')"
      :hint="t('admin.accounts.quotaControl.windowCost.hint')"
      spaced
    >
      <div class="grid grid-cols-2 gap-4">
        <div>
          <label :for="`${id}-windowCostLimit`" class="input-label">{{ t('admin.accounts.quotaControl.windowCost.limit') }}</label>
          <div class="relative">
            <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">$</span>
            <input
              :id="`${id}-windowCostLimit`"
              v-model.number="windowCostLimit"
              type="number"
              min="0"
              step="1"
              class="input pl-7"
              :placeholder="t('admin.accounts.quotaControl.windowCost.limitPlaceholder')"
            />
          </div>
          <p class="input-hint">{{ t('admin.accounts.quotaControl.windowCost.limitHint') }}</p>
        </div>
        <div>
          <label :for="`${id}-windowCostStickyReserve`" class="input-label">{{ t('admin.accounts.quotaControl.windowCost.stickyReserve') }}</label>
          <div class="relative">
            <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">$</span>
            <input
              :id="`${id}-windowCostStickyReserve`"
              v-model.number="windowCostStickyReserve"
              type="number"
              min="0"
              step="1"
              class="input pl-7"
              :placeholder="t('admin.accounts.quotaControl.windowCost.stickyReservePlaceholder')"
            />
          </div>
          <p class="input-hint">{{ t('admin.accounts.quotaControl.windowCost.stickyReserveHint') }}</p>
        </div>
      </div>
    </AccountOption>

    <AccountOption
      v-model="sessionLimitEnabled"
      :label="t('admin.accounts.quotaControl.sessionLimit.label')"
      :hint="t('admin.accounts.quotaControl.sessionLimit.hint')"
      spaced
    >
      <div class="grid grid-cols-2 gap-4">
        <div>
          <label :for="`${id}-maxSessions`" class="input-label">{{ t('admin.accounts.quotaControl.sessionLimit.maxSessions') }}</label>
          <input
            :id="`${id}-maxSessions`"
            v-model.number="maxSessions"
            type="number"
            min="1"
            step="1"
            class="input"
            :placeholder="t('admin.accounts.quotaControl.sessionLimit.maxSessionsPlaceholder')"
          />
          <p class="input-hint">{{ t('admin.accounts.quotaControl.sessionLimit.maxSessionsHint') }}</p>
        </div>
        <div>
          <label :for="`${id}-sessionIdleTimeout`" class="input-label">{{ t('admin.accounts.quotaControl.sessionLimit.idleTimeout') }}</label>
          <div class="relative">
            <input
              :id="`${id}-sessionIdleTimeout`"
              v-model.number="sessionIdleTimeout"
              type="number"
              min="1"
              step="1"
              class="input pr-12"
              :placeholder="t('admin.accounts.quotaControl.sessionLimit.idleTimeoutPlaceholder')"
            />
            <span class="absolute right-3 top-1/2 -translate-y-1/2 text-gray-500 dark:text-gray-400">{{ t('common.minutes') }}</span>
          </div>
          <p class="input-hint">{{ t('admin.accounts.quotaControl.sessionLimit.idleTimeoutHint') }}</p>
        </div>
      </div>
    </AccountOption>

    <AccountOption
      v-model="rpmLimitEnabled"
      :label="t('admin.accounts.quotaControl.rpmLimit.label')"
      :hint="t('admin.accounts.quotaControl.rpmLimit.hint')"
      spaced
    >
      <div class="space-y-4">
        <div>
          <label :for="`${id}-baseRpm`" class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.baseRpm') }}</label>
          <input
            :id="`${id}-baseRpm`"
            v-model.number="baseRpm"
            type="number"
            min="1"
            max="1000"
            step="1"
            class="input"
            :placeholder="t('admin.accounts.quotaControl.rpmLimit.baseRpmPlaceholder')"
          />
          <p class="input-hint">{{ t('admin.accounts.quotaControl.rpmLimit.baseRpmHint') }}</p>
        </div>

        <div>
          <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.strategy') }}</label>
          <div class="flex gap-2">
            <button
              v-for="option in rpmStrategies"
              :key="option.value"
              type="button"
              :aria-pressed="rpmStrategy === option.value"
              :class="[
                'flex-1 rounded-lg px-3 py-2 text-sm font-medium transition-all',
                rpmStrategy === option.value
                  ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                  : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-400 dark:hover:bg-dark-500'
              ]"
              @click="rpmStrategy = option.value"
            >
              <div class="text-center">
                <div>{{ t(option.label) }}</div>
                <div class="mt-0.5 text-[10px] opacity-70">{{ t(option.hint) }}</div>
              </div>
            </button>
          </div>
        </div>

        <div v-if="rpmStrategy === 'tiered'">
          <label :for="`${id}-rpmStickyBuffer`" class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.stickyBuffer') }}</label>
          <input
            :id="`${id}-rpmStickyBuffer`"
            v-model.number="rpmStickyBuffer"
            type="number"
            min="1"
            step="1"
            class="input"
            :placeholder="t('admin.accounts.quotaControl.rpmLimit.stickyBufferPlaceholder')"
          />
          <p class="input-hint">{{ t('admin.accounts.quotaControl.rpmLimit.stickyBufferHint') }}</p>
        </div>
      </div>
      <template #footer>
        <!-- 用户消息限速模式（独立于 RPM 开关，始终可见） -->
        <div class="mt-4">
          <label class="input-label">{{ t('admin.accounts.quotaControl.rpmLimit.userMsgQueue') }}</label>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400 mb-2">
            {{ t('admin.accounts.quotaControl.rpmLimit.userMsgQueueHint') }}
          </p>
          <div class="flex space-x-2">
            <button type="button" v-for="opt in umqModeOptions" :key="opt.value"
              @click="userMsgQueueMode = opt.value"
              :aria-pressed="userMsgQueueMode === opt.value"
              :class="[
                'px-3 py-1.5 text-sm rounded-md border transition-colors',
                userMsgQueueMode === opt.value
                  ? 'bg-primary-600 text-white border-primary-600'
                  : 'bg-white dark:bg-dark-700 text-gray-700 dark:text-gray-300 border-gray-300 dark:border-dark-500 hover:bg-gray-50 dark:hover:bg-dark-600'
              ]">
              {{ opt.label }}
            </button>
          </div>
        </div>
      </template>
    </AccountOption>

    <AccountOption
      v-model="tlsFingerprintEnabled"
      :label="t('admin.accounts.quotaControl.tlsFingerprint.label')"
      :hint="t('admin.accounts.quotaControl.tlsFingerprint.hint')"
    >
      <!-- Profile selector -->
      <div class="mt-3">
        <select v-model="tlsFingerprintProfileId" class="input" :aria-label="t('admin.accounts.quotaControl.tlsFingerprint.label')">
          <option :value="null">{{ t('admin.accounts.quotaControl.tlsFingerprint.defaultProfile') }}</option>
          <option v-if="profiles.length > 0" :value="-1">{{ t('admin.accounts.quotaControl.tlsFingerprint.randomProfile') }}</option>
          <option v-for="p in profiles" :key="p.id" :value="p.id">{{ p.name }}</option>
        </select>
      </div>
    </AccountOption>

    <AccountOption
      v-model="sessionIdMaskingEnabled"
      :label="t('admin.accounts.quotaControl.sessionIdMasking.label')"
      :hint="t('admin.accounts.quotaControl.sessionIdMasking.hint')"
    />

    <AccountOption
      v-model="cacheTTLOverrideEnabled"
      :label="t('admin.accounts.quotaControl.cacheTTLOverride.label')"
      :hint="t('admin.accounts.quotaControl.cacheTTLOverride.hint')"
    >
      <div class="mt-3">
        <label :for="`${id}-cacheTTLOverrideTarget`" class="input-label text-xs">{{ t('admin.accounts.quotaControl.cacheTTLOverride.target') }}</label>
        <select
          :id="`${id}-cacheTTLOverrideTarget`"
          v-model="cacheTTLOverrideTarget"
          class="mt-1 block w-full rounded-md border border-gray-300 bg-white px-3 py-2 text-sm shadow-sm focus:border-primary-500 focus:outline-none focus:ring-1 focus:ring-primary-500 dark:border-dark-500 dark:bg-dark-700 dark:text-white"
        >
          <option value="5m">5m</option>
          <option value="1h">1h</option>
        </select>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('admin.accounts.quotaControl.cacheTTLOverride.targetHint') }}
        </p>
      </div>
    </AccountOption>

    <AccountOption
      v-model="customBaseUrlEnabled"
      :label="t('admin.accounts.quotaControl.customBaseUrl.label')"
      :hint="t('admin.accounts.quotaControl.customBaseUrl.hint')"
    >
      <div class="mt-3">
        <input
          v-model="customBaseUrl"
          :aria-label="t('admin.accounts.quotaControl.customBaseUrl.label')"
          type="text"
          class="input"
          :placeholder="t('admin.accounts.quotaControl.customBaseUrl.urlHint')"
        />
      </div>
    </AccountOption>
  </div>
</template>
