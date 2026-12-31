<template>
  <div class="min-w-0 space-y-3 rounded-lg border border-default p-3 [overflow-wrap:anywhere] md:max-h-[calc(45vh+5rem)] md:overflow-y-auto">
    <div>
      <p class="font-medium text-highlighted">{{ t('admin.groups.modelHub.verify') }}</p>
      <p class="font-mono text-xs text-muted">{{ model.id }}</p>
    </div>
    <div class="space-y-1 text-xs">
      <template v-if="prices.length">
        <p class="text-muted">{{ t('admin.groups.modelHub.pricing') }}</p>
        <dl class="flex flex-wrap gap-x-4 gap-y-1">
          <div v-for="[unit, value] in prices" :key="unit" class="flex min-w-0 flex-wrap gap-1">
            <dt>{{ unit }}</dt>
            <dd class="font-mono">{{ value }}</dd>
          </div>
        </dl>
      </template>
      <p v-else class="text-warning">{{ t('admin.groups.modelHub.noPricing') }}</p>
    </div>
    <p v-if="!model.enabled && model.available" class="text-xs text-muted">
      {{ t('admin.groups.modelHub.selectFirst') }}
    </p>
    <fieldset :disabled="busy || !model.enabled || !model.available" class="min-w-0 space-y-3">
      <label class="block">
        {{ t('admin.groups.modelHub.ceiling') }}
        <input v-model.trim="model.max_cost" type="text" inputmode="decimal" class="input mt-1"
          data-testid="hub-ceiling" :aria-invalid="costError" @input="model.verified = false" />
        <span v-if="costError" role="alert" class="text-xs text-error">{{ t('admin.groups.modelHub.ceilingError') }}</span>
        <span v-else class="input-hint">{{ t('admin.groups.modelHub.ceilingHint') }}</span>
      </label>
      <details class="rounded-md bg-muted p-2">
        <summary class="cursor-pointer font-medium">{{ t('admin.groups.modelHub.params') }}</summary>
        <p class="my-2 text-xs text-muted">{{ t('admin.groups.modelHub.paramsHint') }}</p>
        <p v-if="required.length" class="mb-2 text-xs text-muted">{{ t('admin.groups.modelHub.required', { value: required }) }}</p>
        <div class="grid gap-2 sm:grid-cols-2">
          <div v-for="field in fields" :key="field.key" class="min-w-0 space-y-1 text-xs"
            :class="{ 'sm:col-span-2': field.options?.length }">
            <label v-if="field.kind === 'toggle'" class="flex items-center gap-2 py-2">
              <input type="checkbox" :checked="!!model.params?.[field.key]"
                @change="update(field.key, ($event.target as HTMLInputElement).checked)" />
              {{ label(field.key) }}
            </label>
            <fieldset v-else-if="field.options?.length" class="min-w-0">
              <legend class="mb-1">{{ label(field.key) }}</legend>
              <div class="flex max-h-32 flex-wrap gap-x-3 gap-y-2 overflow-y-auto">
                <label v-for="option in field.options" :key="option" class="flex min-w-0 items-center gap-1">
                  <input type="checkbox" :checked="values(field.key).includes(option)"
                    :disabled="optionLocked(field.key, option)"
                    @change="toggleOption(field.key, option, field.options)" />
                  {{ field.key === 'durations' && option === -1 ? automaticDuration.label : option }}
                </label>
              </div>
              <p v-if="field.key === 'durations' && field.options.includes(-1)" class="mt-1 text-muted">
                {{ automaticDuration.hint }}
              </p>
            </fieldset>
            <label v-else-if="field.kind === 'referenceCount'" class="block">
              {{ label(field.key) }}
              <span class="text-muted">{{ countRange(field.min, field.max) }}</span>
              <input type="number" class="input mt-1" :name="field.key" :min="field.min" :max="field.max"
                :placeholder="countText.inherit" :value="countValue(field.key, field.max)"
                @input="updateCount(field.key, $event.target as HTMLInputElement)" />
            </label>
            <label v-else-if="field.kind === 'number'" class="block">
              {{ label(field.key) }} ({{ field.min }}–{{ field.max }})
              <input type="number" class="input mt-1" :min="field.min" :max="field.max"
                :step="field.key.endsWith('_speed') ? 'any' : 1" :name="field.key"
                :value="model.params?.[field.key]"
                @input="updateNumber(field.key, $event.target as HTMLInputElement)" />
            </label>
            <label v-else class="block">
              {{ label(field.key) }}
              <input type="text" class="input mt-1" :name="field.key"
                :value="raw[field.key] ?? values(field.key).join(', ')"
                @input="updateList(field.key, ($event.target as HTMLInputElement).value)" />
            </label>
            <p v-if="!validField(model, field)" class="text-error">
              {{ field.kind === 'referenceCount' ? countText.invalid : t('admin.groups.modelHub.paramError') }}
            </p>
          </div>
        </div>
      </details>
      <p v-if="!validParams(model)" role="alert" class="text-xs text-error">{{ t('admin.groups.modelHub.paramsError') }}</p>
      <label class="flex items-start gap-2">
        <input v-model="model.verified" type="checkbox" class="mt-1 shrink-0" data-testid="hub-verified"
          :disabled="!validCeiling(model.max_cost) || !validParams(model)" />
        {{ t('admin.groups.modelHub.confirmPrice') }}
      </label>
    </fieldset>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive } from 'vue'
import { useI18n } from 'vue-i18n'
import type { HubModel } from './api'
import { paramFields, validCeiling, validField, validParams } from './settings'

defineProps<{ busy: boolean }>()
const model = defineModel<HubModel>({ required: true })
const { t, locale } = useI18n()
const automaticDuration = computed(() => locale.value === 'zh'
  ? { label: '自动时长', hint: '开启自动时长时，请至少保留一个固定时长。未指定时长时，默认使用勾选的第一个固定时长。' }
  : { label: 'Automatic duration', hint: 'Keep at least one fixed duration when allowing automatic duration. The first selected fixed duration is the default.' })
const countText = computed(() => locale.value === 'zh'
  ? { inherit: '留空按上游可用范围', min: '至少', max: '上游最多', invalid: '请输入范围内的正整数或留空。' }
  : { inherit: 'Blank uses upstream limits', min: 'Minimum', max: 'Upstream maximum', invalid: 'Enter a positive integer within range or leave blank.' })
const raw = reactive<Record<string, string>>({})
const prices = computed(() => Object.entries(model.value.pricing ?? {}).filter(([key]) => !key.startsWith('_')))
const costError = computed(() => !!model.value.max_cost && !validCeiling(model.value.max_cost))
const fields = computed(() => paramFields(model.value))
const required = computed(() => {
  const values = model.value.discovered_params?.required_inputs
  return Array.isArray(values) ? values.join(', ') : ''
})

function label(key: string) {
  const unit = key === 'max_input' && model.value.capability === 'transcription' ? 'max_bytes' : key
  return t('admin.groups.modelHub.param.' + unit)
}

function values(key: string): (string | number)[] {
  const value = model.value.params?.[key]
  return Array.isArray(value) ? value : []
}

function update(key: string, value: unknown) {
  const params = { ...model.value.params }
  if (value == null) delete params[key]
  else params[key] = value
  model.value = { ...model.value, verified: false, params }
}

function optionLocked(key: string, option: string | number) {
  if (key === 'inputs') return option === 'text' && values(key).includes('text')
  if (key !== 'durations') return false
  const selected = model.value.params?.durations ?? []
  if (option === -1) return !selected.length
  return selected.length === 2 && selected.includes(-1) && selected.includes(Number(option))
}

function toggleOption(key: string, option: string | number, options: (string | number)[]) {
  const selected = new Set(values(key))
  if (selected.has(option)) selected.delete(option)
  else selected.add(option)
  // Preserve discovery order because the first value can be the request default.
  const next = options.filter(item => selected.has(item))
  update(key, next.length || model.value.discovered_params?.[key] ? next : undefined)
}

function countRange(min = 1, max?: number) {
  return [min > 1 && `${countText.value.min} ${min}`, max && `${countText.value.max} ${max}`].filter(Boolean).join(' · ')
}

function countValue(key: string, max?: number) {
  const value = model.value.params?.[key]
  // The server may materialize a declared upstream maximum on readback.
  return raw[key] ?? (value === max || value === 0 ? '' : value)
}

function updateCount(key: string, input: HTMLInputElement) {
  const clear = !input.validity.badInput && (!input.value || input.valueAsNumber === 0)
  raw[key] = clear ? '' : input.value
  update(key, clear ? undefined : input.valueAsNumber)
}

function updateNumber(key: string, input: HTMLInputElement) {
  update(key, input.value || input.validity.badInput ? input.valueAsNumber : model.value.discovered_params?.[key])
}

function updateList(key: string, text: string) {
  raw[key] = text
  const items = text.split(/[,，]/).map(value => value.trim())
  update(key, !text.trim() ? undefined : key === 'durations' ? items.map(Number) : items)
}
</script>
