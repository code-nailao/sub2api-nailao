<template>
  <div class="relative" ref="containerRef">
    <UButton
      type="button"
      color="neutral"
      variant="outline"
      :aria-expanded="isOpen"
      :aria-controls="isOpen ? panelId : undefined"
      :class="['date-picker-trigger min-h-[var(--su-control-height)] gap-2', isOpen && 'date-picker-trigger-open ring-primary']"
      @click="toggle"
    >
      <Icon name="calendar" size="sm" class="date-picker-icon text-muted" aria-hidden="true" />
      <span class="date-picker-value">{{ displayValue }}</span>
      <Icon
        name="chevronDown"
        size="sm"
        aria-hidden="true"
        :class="['date-picker-chevron text-muted transition-transform motion-reduce:transition-none', isOpen && 'rotate-180']"
      />
    </UButton>

    <Transition name="date-picker-dropdown">
      <div
        v-if="isOpen"
        :id="panelId"
        class="date-picker-dropdown absolute z-[100] mt-2 overflow-hidden rounded-[var(--su-panel-radius)] border border-default bg-default shadow-lg"
        :style="dropdownStyle"
      >
        <div class="date-picker-presets grid grid-cols-2 gap-1 p-2">
          <UButton
            v-for="preset in presets"
            :key="preset.value"
            type="button"
            size="sm"
            :color="isPresetActive(preset) ? 'primary' : 'neutral'"
            :variant="isPresetActive(preset) ? 'solid' : 'ghost'"
            :aria-pressed="isPresetActive(preset)"
            :class="['date-picker-preset', isPresetActive(preset) && 'date-picker-preset-active']"
            @click="selectPreset(preset)"
          >
            {{ t(preset.labelKey) }}
          </UButton>
        </div>

        <div class="date-picker-divider border-t border-default"></div>

        <div class="date-picker-custom flex items-end gap-2 p-3">
          <div class="date-picker-field min-w-0 flex-1">
            <label :for="`${panelId}-start`" class="date-picker-label mb-1 block text-xs font-medium text-muted">
              {{ t('dates.startDate') }}
            </label>
            <UInput
              :id="`${panelId}-start`"
              v-model="localStartDate"
              type="date"
              :max="localEndDate || tomorrow()"
              class="w-full"
              :ui="{ base: 'date-picker-input min-w-0 px-2 text-sm' }"
              @change="onDateChange"
            />
          </div>
          <div class="date-picker-separator flex items-center justify-center pb-1">
            <Icon name="arrowRight" size="sm" class="text-muted" aria-hidden="true" />
          </div>
          <div class="date-picker-field min-w-0 flex-1">
            <label :for="`${panelId}-end`" class="date-picker-label mb-1 block text-xs font-medium text-muted">
              {{ t('dates.endDate') }}
            </label>
            <UInput
              :id="`${panelId}-end`"
              v-model="localEndDate"
              type="date"
              :min="localStartDate"
              :max="tomorrow()"
              class="w-full"
              :ui="{ base: 'date-picker-input min-w-0 px-2 text-sm' }"
              @change="onDateChange"
            />
          </div>
        </div>

        <div class="date-picker-actions flex justify-end p-2 pt-0">
          <UButton type="button" size="sm" class="date-picker-apply px-4" @click="apply">
            {{ t('dates.apply') }}
          </UButton>
        </div>
      </div>
    </Transition>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, useId } from 'vue'
import UButton from '@nuxt/ui/components/Button.vue'
import UInput from '@nuxt/ui/components/Input.vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'

interface DatePreset {
  labelKey: string
  value: string
  getRange: () => { start: string; end: string }
}

interface Props {
  startDate: string
  endDate: string
}

interface Emits {
  (e: 'update:startDate', value: string): void
  (e: 'update:endDate', value: string): void
  (e: 'change', range: { startDate: string; endDate: string; preset: string | null }): void
}

const props = defineProps<Props>()
const emit = defineEmits<Emits>()

const { t, locale } = useI18n()

const panelId = useId()
const isOpen = ref(false)
const containerRef = ref<HTMLElement | null>(null)
const dropdownStyle = ref({ left: '0px', width: '320px' })
const localStartDate = ref(props.startDate)
const localEndDate = ref(props.endDate)
const activePreset = ref<string | null>('last24Hours')

const today = () => formatDateToString(new Date())

// Tomorrow's date - used for max date to handle timezone differences
// When user is in a timezone behind the server, "today" on server might be "tomorrow" locally
const tomorrow = () => {
  const d = new Date()
  d.setDate(d.getDate() + 1)
  return formatDateToString(d)
}

// Helper function to format date to YYYY-MM-DD using local timezone
const formatDateToString = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

const presets: DatePreset[] = [
  {
    labelKey: 'dates.today',
    value: 'today',
    getRange: () => {
      const t = today()
      return { start: t, end: t }
    }
  },
  {
    labelKey: 'dates.yesterday',
    value: 'yesterday',
    getRange: () => {
      const d = new Date()
      d.setDate(d.getDate() - 1)
      const yesterday = formatDateToString(d)
      return { start: yesterday, end: yesterday }
    }
  },
  {
    labelKey: 'dates.last24Hours',
    value: 'last24Hours',
    getRange: () => {
      const end = new Date()
      const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
      return {
        start: formatDateToString(start),
        end: formatDateToString(end)
      }
    }
  },
  {
    labelKey: 'dates.last7Days',
    value: '7days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 6)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.last14Days',
    value: '14days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 13)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.last30Days',
    value: '30days',
    getRange: () => {
      const end = today()
      const d = new Date()
      d.setDate(d.getDate() - 29)
      const start = formatDateToString(d)
      return { start, end }
    }
  },
  {
    labelKey: 'dates.thisMonth',
    value: 'thisMonth',
    getRange: () => {
      const now = new Date()
      const start = formatDateToString(new Date(now.getFullYear(), now.getMonth(), 1))
      return { start, end: today() }
    }
  },
  {
    labelKey: 'dates.lastMonth',
    value: 'lastMonth',
    getRange: () => {
      const now = new Date()
      const start = formatDateToString(new Date(now.getFullYear(), now.getMonth() - 1, 1))
      const end = formatDateToString(new Date(now.getFullYear(), now.getMonth(), 0))
      return { start, end }
    }
  }
]

const displayValue = computed(() => {
  if (activePreset.value) {
    const preset = presets.find((p) => p.value === activePreset.value)
    if (preset) return t(preset.labelKey)
  }

  if (localStartDate.value && localEndDate.value) {
    if (localStartDate.value === localEndDate.value) {
      return formatDate(localStartDate.value)
    }
    return `${formatDate(localStartDate.value)} - ${formatDate(localEndDate.value)}`
  }

  return t('dates.selectDateRange')
})

const formatDate = (dateStr: string): string => {
  const date = new Date(dateStr + 'T00:00:00')
  const dateLocale = locale.value === 'zh' ? 'zh-CN' : 'en-US'
  return date.toLocaleDateString(dateLocale, { month: 'short', day: 'numeric' })
}

const isPresetActive = (preset: DatePreset): boolean => {
  return activePreset.value === preset.value
}

const selectPreset = (preset: DatePreset) => {
  const range = preset.getRange()
  localStartDate.value = range.start
  localEndDate.value = range.end
  activePreset.value = preset.value
}

const onDateChange = () => {
  // Check if current dates match any preset
  activePreset.value = null
  for (const preset of presets) {
    const range = preset.getRange()
    if (range.start === localStartDate.value && range.end === localEndDate.value) {
      activePreset.value = preset.value
      break
    }
  }
}

const updateDropdownPosition = () => {
  const container = containerRef.value
  const viewportWidth = document.documentElement.clientWidth
  if (!container || !viewportWidth) return

  const gutter = 8
  const width = Math.min(320, Math.max(0, viewportWidth - gutter * 2))
  const { left } = container.getBoundingClientRect()
  const visibleLeft = Math.min(Math.max(left, gutter), viewportWidth - gutter - width)
  dropdownStyle.value = { left: `${visibleLeft - left}px`, width: `${width}px` }
}

const handleAncestorTransitionEnd = (event: TransitionEvent) => {
  // A responsive layout can move the trigger after the resize event.
  if (event.target instanceof Element && event.target.contains(containerRef.value)) {
    updateDropdownPosition()
  }
}

const toggle = () => {
  if (!isOpen.value) updateDropdownPosition()
  isOpen.value = !isOpen.value
}

const apply = () => {
  emit('update:startDate', localStartDate.value)
  emit('update:endDate', localEndDate.value)
  emit('change', {
    startDate: localStartDate.value,
    endDate: localEndDate.value,
    preset: activePreset.value
  })
  isOpen.value = false
}

const handleClickOutside = (event: MouseEvent) => {
  if (containerRef.value && !containerRef.value.contains(event.target as Node)) {
    isOpen.value = false
  }
}

const handleEscape = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && isOpen.value && !event.isComposing && !event.defaultPrevented) {
    event.preventDefault()
    isOpen.value = false
    containerRef.value?.querySelector<HTMLButtonElement>('.date-picker-trigger')?.focus()
  }
}

watch(
  isOpen,
  (open, _previous, onCleanup) => {
    if (open) {
      window.addEventListener('resize', updateDropdownPosition)
      document.addEventListener('transitionend', handleAncestorTransitionEnd)
      onCleanup(() => {
        window.removeEventListener('resize', updateDropdownPosition)
        document.removeEventListener('transitionend', handleAncestorTransitionEnd)
      })
      return
    }

    // Restore the applied range after dismissal, including parent updates from Apply.
    localStartDate.value = props.startDate
    localEndDate.value = props.endDate
    onDateChange()
  },
  { flush: 'post' }
)

// Sync local state with props
watch(
  () => props.startDate,
  (val) => {
    localStartDate.value = val
    onDateChange()
  }
)

watch(
  () => props.endDate,
  (val) => {
    localEndDate.value = val
    onDateChange()
  }
)

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  document.addEventListener('keydown', handleEscape, true)
  // Initialize active preset detection
  onDateChange()
})

onUnmounted(() => {
  document.removeEventListener('click', handleClickOutside)
  document.removeEventListener('keydown', handleEscape, true)
})
</script>

<style scoped>
.date-picker-field :deep(.date-picker-input::-webkit-calendar-picker-indicator) {
  cursor: pointer;
  opacity: .7;
}

.date-picker-field :deep(.date-picker-input::-webkit-calendar-picker-indicator:hover) {
  opacity: 1;
}

@media (prefers-reduced-motion: no-preference) {
  .date-picker-dropdown-enter-active,
  .date-picker-dropdown-leave-active {
    transition: opacity var(--su-transition), transform var(--su-transition);
  }

  .date-picker-dropdown-enter-from,
  .date-picker-dropdown-leave-to {
    opacity: 0;
    transform: translateY(-8px);
  }
}
</style>
