import { adminAPI } from '@/api/admin'
import type { AdminGroup, CodexModelsManifestConfig, GroupPlatform } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { createModelAllowlistCandidatesTracker } from '@/views/admin/modelAllowlistCandidates'
import {
  hydrateModelAllowlistState, setModelAllowlistCandidates, buildModelAllowlistConfig
} from '@/views/admin/groupModelAllowlist'

export interface SimpleAccount {
  id: number
  name: string
}

// 模型路由规则类型
export interface ModelRoutingRule {
  pattern: string
  accounts: SimpleAccount[]
}

function manifestConfig(saved?: CodexModelsManifestConfig): CodexModelsManifestConfig {
  return {
    enabled: saved?.enabled ?? false,
    account_ids: [...(saved?.account_ids ?? [])],
    fallback_to_scheduler: saved?.fallback_to_scheduler ?? false,
    keep_hidden_auto_modes: saved?.keep_hidden_auto_modes ?? false
  }
}

export function createGroupModels(group?: AdminGroup) {
  return {
    // Saved choices must be editable even before candidates load or if the lookup fails.
    allowlist: hydrateModelAllowlistState(group?.model_allowlist, []),
    loading: false,
    manifest: manifestConfig(group?.codex_models_manifest_config),
    accountNames: {} as Record<number, string>,
    routing: [] as ModelRoutingRule[]
  }
}

type GroupModels = ReturnType<typeof createGroupModels>

// 将 UI 格式的路由规则转换为 API 格式
const convertRoutingRulesToApiFormat = (
  rules: ModelRoutingRule[],
): Record<string, number[]> | null => {
  const result: Record<string, number[]> = {}
  let hasValidRules = false

  for (const rule of rules) {
    const pattern = rule.pattern.trim()
    if (!pattern) continue

    const accountIds = rule.accounts.map((a) => a.id).filter((id) => id > 0)

    if (accountIds.length > 0) {
      result[pattern] = accountIds
      hasValidRules = true
    }
  }

  return hasValidRules ? result : null
}

// 将 API 格式的路由规则转换为 UI 格式（需要加载账号名称）
const convertApiFormatToRoutingRules = async (
  apiFormat: Record<string, number[]> | null,
): Promise<ModelRoutingRule[]> => {
  if (!apiFormat) return []

  const rules: ModelRoutingRule[] = []
  for (const [pattern, accountIds] of Object.entries(apiFormat)) {
    // 加载账号信息
    const accounts: SimpleAccount[] = []
    for (const id of accountIds) {
      try {
        const account = await adminAPI.accounts.getById(id)
        accounts.push({ id: account.id, name: account.name })
      } catch {
        // 如果账号不存在，仍然显示 ID
        accounts.push({ id, name: `#${id}` })
      }
    }
    rules.push({ pattern, accounts })
  }
  return rules
}

export function groupModelsPayload(models: GroupModels, platform: GroupPlatform, original?: AdminGroup) {
  // On update null preserves the map. Only removing all saved rows explicitly clears it.
  const removedAllRoutes = models.routing.length === 0 && Object.keys(original?.model_routing ?? {}).length > 0
  return {
    model_routing: removedAllRoutes ? {} : convertRoutingRulesToApiFormat(models.routing),
    model_allowlist: buildModelAllowlistConfig(models.allowlist),
    // The create endpoint never accepts an enabled fixed-account manifest.
    codex_models_manifest_config: manifestConfig(original && platform === 'openai' ? models.manifest : undefined)
  }
}

export function useGroupModels() {
  const authStore = useAuthStore()
  const tracker = createModelAllowlistCandidatesTracker()

  async function loadCandidates(models: GroupModels, platform: GroupPlatform, group?: AdminGroup) {
    if (authStore.isSimpleMode) return
    const mode = group ? 'edit' : 'create'
    const request = { mode, groupID: group?.id ?? 0, platform } as const
    const version = tracker.next(request)
    models.loading = true
    try {
      const candidates = await adminAPI.groups.getModelAllowlistCandidates(request.groupID, platform)
      if (tracker.isCurrent(version, request)) setModelAllowlistCandidates(models.allowlist, candidates)
    } catch (error) {
      if (tracker.isCurrent(version, request)) console.error('Error loading group model candidates:', error)
    } finally {
      if (tracker.isCurrent(version, request)) models.loading = false
    }
  }

  async function loadAccounts(models: GroupModels, group: AdminGroup) {
    // Names are scoped to the draft that requested them. The field displays #id on lookup failure.
    for (const id of models.manifest.account_ids) {
      adminAPI.accounts.getById(id)
        .then(account => { models.accountNames[id] = account.name })
        .catch(() => { /* Preserve the saved ID even if the account is unavailable. */ })
    }
    models.routing = await convertApiFormatToRoutingRules(group.model_routing)
  }

  return { loadAccounts, loadCandidates }
}
