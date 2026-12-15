import { reactive, ref, watch, type Ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type {
  AdminGroup, CompositeModelRoute, CompositeModelRouteInput, CompositeRouteDecision, CompositeRouteEndpoint
} from '@/types'

function emptyRoute(): Required<CompositeModelRouteInput> {
  return {
    public_model: '', match_type: 'exact', target_platform: 'openai',
    upstream_model: '', endpoint: 'any', priority: 100, enabled: true, notes: ''
  }
}

export function useCompositeRoutes(group: Readonly<Ref<AdminGroup | null>>) {
  const { t } = useI18n()
  const appStore = useAppStore()
  const compositeRoutes = ref<CompositeModelRoute[]>([])
  const compositeRoutesLoading = ref(false)
  const compositeRouteSaving = ref(false)
  const compositeRouteEditingId = ref<number | null>(null)
  const compositePreviewModel = ref('')
  const compositePreviewEndpoint = ref<CompositeRouteEndpoint>('any')
  const compositePreviewLoading = ref(false)
  const compositePreviewDecision = ref<CompositeRouteDecision | null>(null)
  const compositeRouteForm = reactive(emptyRoute())
  let session = 0
  let listVersion = 0
  let previewVersion = 0

  function resetCompositeRouteForm() {
    compositeRouteEditingId.value = null
    Object.assign(compositeRouteForm, emptyRoute())
  }

  const editCompositeRoute = (route: CompositeModelRoute) => {
    compositeRouteEditingId.value = route.id
    compositeRouteForm.public_model = route.public_model
    compositeRouteForm.match_type = route.match_type
    compositeRouteForm.target_platform = route.target_platform
    compositeRouteForm.upstream_model = route.upstream_model
    compositeRouteForm.endpoint = route.endpoint
    compositeRouteForm.priority = route.priority || 100
    compositeRouteForm.enabled = route.enabled
    compositeRouteForm.notes = route.notes || ''
  }

  function reportError(error: unknown, key: string) {
    const data = (error as { response?: { data?: { detail?: string; message?: string } } })?.response?.data
    appStore.showError(data?.detail || data?.message || t(`admin.groups.compositeRoutes.${key}`))
    console.error('Composite route request failed:', error)
  }

  async function loadCompositeRoutes() {
    if (!group.value) return
    const version = ++listVersion
    compositeRoutesLoading.value = true
    try {
      const routes = await adminAPI.groups.listCompositeRoutes(group.value.id)
      if (version === listVersion) {
        compositeRoutes.value = [...routes].sort((a, b) => a.priority - b.priority || a.id - b.id)
      }
    } catch (error) {
      if (version === listVersion) reportError(error, 'failedToLoad')
    } finally {
      if (version === listVersion) compositeRoutesLoading.value = false
    }
  }

  const toCompositeRouteInput = (): CompositeModelRouteInput => ({
    public_model: compositeRouteForm.public_model.trim(),
    match_type: compositeRouteForm.match_type,
    target_platform: compositeRouteForm.target_platform,
    upstream_model: compositeRouteForm.upstream_model.trim(),
    endpoint: compositeRouteForm.endpoint,
    priority: Number(compositeRouteForm.priority) || 100,
    enabled: compositeRouteForm.enabled,
    notes: compositeRouteForm.notes.trim(),
  })

  async function saveCompositeRoute() {
    if (!group.value || compositeRouteSaving.value) return
    if (!compositeRouteForm.public_model.trim()) {
      appStore.showError(t('admin.groups.compositeRoutes.publicModelRequired'))
      return
    }
    const current = session
    const id = compositeRouteEditingId.value
    compositeRouteSaving.value = true
    try {
      const payload = toCompositeRouteInput()
      if (id !== null) {
        await adminAPI.groups.updateCompositeRoute(group.value.id, id, payload)
      } else {
        await adminAPI.groups.createCompositeRoute(group.value.id, payload)
      }
      appStore.showSuccess(t(id !== null ? 'admin.groups.compositeRoutes.routeUpdated' : 'admin.groups.compositeRoutes.routeCreated'))
      if (current !== session) return
      resetCompositeRouteForm()
      await loadCompositeRoutes()
    } catch (error) {
      reportError(error, 'failedToSave')
    } finally {
      if (current === session) compositeRouteSaving.value = false
    }
  }

  async function deleteCompositeRoute(route: CompositeModelRoute) {
    if (!group.value || !window.confirm(t('admin.groups.compositeRoutes.deleteConfirm'))) return
    const current = session
    try {
      await adminAPI.groups.deleteCompositeRoute(group.value.id, route.id)
      appStore.showSuccess(t('admin.groups.compositeRoutes.routeDeleted'))
      if (current !== session) return
      if (compositeRouteEditingId.value === route.id) resetCompositeRouteForm()
      await loadCompositeRoutes()
    } catch (error) {
      reportError(error, 'failedToDelete')
    }
  }

  async function previewCompositeRoute() {
    const model = compositePreviewModel.value.trim()
    if (!group.value || !model) return
    const version = ++previewVersion
    compositePreviewLoading.value = true
    try {
      const result = await adminAPI.groups.previewCompositeRoute(group.value.id, {
        model, endpoint: compositePreviewEndpoint.value
      })
      if (version === previewVersion) compositePreviewDecision.value = result
    } catch (error) {
      if (version === previewVersion) reportError(error, 'failedToPreview')
    } finally {
      if (version === previewVersion) compositePreviewLoading.value = false
    }
  }

  watch(group, (target) => {
    session++
    listVersion++
    previewVersion++
    compositeRoutes.value = []
    compositeRouteSaving.value = false
    compositePreviewLoading.value = false
    compositePreviewModel.value = ''
    compositePreviewEndpoint.value = 'any'
    compositePreviewDecision.value = null
    resetCompositeRouteForm()
    if (target) void loadCompositeRoutes()
  }, { immediate: true })

  return {
    compositeRoutes, compositeRoutesLoading, compositeRouteSaving, compositeRouteEditingId,
    compositePreviewModel, compositePreviewEndpoint, compositePreviewLoading, compositePreviewDecision,
    compositeRouteForm, resetCompositeRouteForm, editCompositeRoute, loadCompositeRoutes,
    saveCompositeRoute, deleteCompositeRoute, previewCompositeRoute
  }
}
