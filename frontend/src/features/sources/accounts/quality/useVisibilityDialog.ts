import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores'

export const QualityVisibilityDialog = defineAsyncComponent(() => import('./QualityVisibilityDialog.vue'))

export function useVisibilityDialog() {
  const auth = useAuthStore()
  const { t: tr } = useI18n({ useScope: 'local', messages: {
    zh: { visibility: '探针与指标分组排除' },
    en: { visibility: 'Probe and metric group exclusions' }
  } })
  const visibilityLabel = computed(() => tr('visibility'))
  const canEditVisibility = computed(() => auth.isAdmin)
  // Undefined until first use: don't fetch the editor or settings on page load.
  const visibilityOpen = ref<boolean>()
  watch([() => auth.user?.id, canEditVisibility], () => { visibilityOpen.value = undefined })
  return { visibilityLabel, canEditVisibility, visibilityOpen }
}
