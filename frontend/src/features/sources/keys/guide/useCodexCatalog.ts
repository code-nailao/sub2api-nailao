import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import { saveAs } from 'file-saver'
import { buildCodexModelCatalogUrl, fetchCodexModelsManifest, type CodexModelsManifestResult } from '@/api/codex'
import type { GroupPlatform } from '@/types'
import { parseCodexCatalogModels } from '@/utils/codexCatalogConfig'
import { catalogFilePath, catalogFilename } from './codexFiles'

export function useCodexCatalog(
  props: { apiKey: string; baseUrl: string; platform: GroupPlatform | null },
  enabled: Ref<boolean>,
  shell: Ref<string>
) {
  const state = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
  const mode = ref<'remote' | 'file'>('remote')
  const manifest = shallowRef<CodexModelsManifestResult>()
  const oversized = computed(() => (manifest.value?.responseBytes ?? 0) > 1024 * 1024)
  const models = computed(() => parseCodexCatalogModels(manifest.value?.content))
  const location = computed(() => {
    if (mode.value === 'remote') return buildCodexModelCatalogUrl(props.baseUrl)
    return catalogFilePath(shell.value === 'windows')
  })
  let controller: AbortController | undefined

  function reset() {
    controller?.abort()
    controller = undefined
    manifest.value = undefined
    state.value = 'idle'
  }

  // Transports share one catalog. A different key, endpoint or platform must fetch its own.
  watch([enabled, () => props.platform, () => props.baseUrl, () => props.apiKey], reset)
  onScopeDispose(reset)

  async function load() {
    if (!enabled.value || !props.apiKey || state.value === 'loading') return
    controller = new AbortController()
    const { signal } = controller
    state.value = 'loading'
    try {
      const result = await fetchCodexModelsManifest(props.baseUrl, props.apiKey, signal)
      if (signal.aborted) return
      manifest.value = result
      if (oversized.value) mode.value = 'file'
      state.value = 'ready'
    } catch {
      if (!signal.aborted) state.value = 'error'
    } finally {
      if (!signal.aborted) controller = undefined
    }
  }

  function download() {
    if (!manifest.value?.content) return
    saveAs(
      new Blob([manifest.value.content], { type: 'application/json;charset=utf-8' }),
      catalogFilename
    )
  }

  return { mode, state, location, oversized, models, manifest, load, download }
}
