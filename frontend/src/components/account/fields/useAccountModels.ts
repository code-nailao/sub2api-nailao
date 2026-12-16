import { ref } from 'vue'
import { buildModelMappingObject, splitModelMappingObject, type ModelMappingEntry } from '@/composables/useModelWhitelist'

export function useAccountModels(action: 'create' | 'edit') {
  const modelRestrictionMode = ref<'whitelist' | 'mapping'>('whitelist')
  const allowedModels = ref<string[]>([])
  const modelMappings = ref<ModelMappingEntry[]>([])
  const openAICompactModelMappings = ref<ModelMappingEntry[]>([])
  const antigravityModelMappings = ref<ModelMappingEntry[]>([])

  function loadModelRestrictionFromMapping(mapping?: Record<string, unknown>) {
    const parsed = splitModelMappingObject(mapping)
    allowedModels.value = parsed.allowedModels
    modelMappings.value = parsed.modelMappings
    modelRestrictionMode.value = parsed.modelMappings.length && !parsed.allowedModels.length
      ? 'mapping'
      : 'whitelist'
  }

  // A new account submits the active tab. Editing must retain entries on both tabs.
  function buildModelRestrictionMapping() {
    return buildModelMappingObject(
      action === 'create' ? modelRestrictionMode.value : 'combined',
      allowedModels.value,
      modelMappings.value
    )
  }

  const buildOpenAICompactModelMapping = () =>
    buildModelMappingObject('mapping', [], openAICompactModelMappings.value)
  const buildAntigravityModelMapping = () =>
    buildModelMappingObject('mapping', [], antigravityModelMappings.value)

  return {
    modelRestrictionMode,
    allowedModels,
    modelMappings,
    openAICompactModelMappings,
    antigravityModelMappings,
    loadModelRestrictionFromMapping,
    buildModelRestrictionMapping,
    buildOpenAICompactModelMapping,
    buildAntigravityModelMapping
  }
}
