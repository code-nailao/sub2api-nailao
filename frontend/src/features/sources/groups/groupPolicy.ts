import type { AdminGroup, GroupPlatform } from '@/types'
import { normalizeGroupOpenAIFast } from '@/views/admin/groupsOpenAIFast'
import {
  messagesDispatchConfigToFormState, messagesDispatchFormStateToConfig,
  resetMessagesDispatchFormState, supportsMessagesDispatchPlatform
} from '@/views/admin/groupsMessagesDispatch'
import {
  normalizeReasoningEffortForPlatform, normalizeReasoningEffortOverLimit,
  reasoningEffortMappingsToAPI, reasoningEffortMappingsToRows,
  reasoningEffortOverLimitDowngrade, supportsReasoningEffortPolicyPlatform
} from '@/views/admin/groupsReasoningEffort'
import { normalizeSupportedModelScopesForPlatform } from '@/views/admin/groupsSupportedModelScopes'

export const supportsLivePlatform = (platform: GroupPlatform) =>
  platform === 'openai' || platform === 'composite'

export const supportsAccountFilters = (platform: GroupPlatform) =>
  ['openai', 'antigravity', 'anthropic', 'gemini'].includes(platform)

export const supportsInvalidRequestFallback = (platform: GroupPlatform) =>
  platform === 'anthropic' || platform === 'antigravity'

export function createGroupPolicy(group?: AdminGroup) {
  const platform = group?.platform ?? 'anthropic'
  return {
    ...messagesDispatchConfigToFormState(group?.messages_dispatch_model_config),
    allow_messages_dispatch: group?.allow_messages_dispatch ?? false,
    allow_live: group?.allow_live ?? false,
    max_reasoning_effort: normalizeReasoningEffortForPlatform(platform, group?.max_reasoning_effort),
    max_reasoning_effort_over_limit: normalizeReasoningEffortOverLimit(group?.max_reasoning_effort_over_limit),
    reasoning_effort_mappings: reasoningEffortMappingsToRows(group?.reasoning_effort_mappings, platform),
    force_openai_fast: group?.force_openai_fast ?? false,
    force_openai_ultrafast: group?.force_openai_ultrafast ?? false,
    free_openai_fast: group?.free_openai_fast ?? false,
    openai_service_tier_policy: group?.openai_service_tier_policy ?? '',
    request_speed_selection_enabled: group?.request_speed_selection_enabled ?? false,
    default_request_speed_tier: group?.default_request_speed_tier ?? 'ultrafast',
    claude_code_only: group?.claude_code_only ?? false,
    fallback_group_id: group?.fallback_group_id ?? null,
    fallback_group_id_on_invalid_request: group?.fallback_group_id_on_invalid_request ?? null,
    require_oauth_only: group?.require_oauth_only ?? false,
    require_privacy_set: group?.require_privacy_set ?? false,
    supported_model_scopes: [...(group?.supported_model_scopes ?? ['claude', 'gemini_text', 'gemini_image'])],
    mcp_xml_inject: group?.mcp_xml_inject ?? true,
    model_routing_enabled: group?.model_routing_enabled ?? false
  }
}

export type GroupPolicy = ReturnType<typeof createGroupPolicy>

export function applyPlatformPolicy(policy: GroupPolicy, platform: GroupPlatform) {
  if (!supportsInvalidRequestFallback(platform)) policy.fallback_group_id_on_invalid_request = null
  if (!supportsMessagesDispatchPlatform(platform)) resetMessagesDispatchFormState(policy)
  if (!supportsLivePlatform(platform)) policy.allow_live = false
  if (!supportsAccountFilters(platform)) {
    policy.require_oauth_only = false
    policy.require_privacy_set = false
  }
  policy.max_reasoning_effort = normalizeReasoningEffortForPlatform(platform, policy.max_reasoning_effort)
  policy.max_reasoning_effort_over_limit = supportsReasoningEffortPolicyPlatform(platform)
    ? normalizeReasoningEffortOverLimit(policy.max_reasoning_effort_over_limit)
    : reasoningEffortOverLimitDowngrade
  policy.reasoning_effort_mappings = reasoningEffortMappingsToRows(
    reasoningEffortMappingsToAPI(policy.reasoning_effort_mappings), platform
  )
}

export function groupPolicyPayload(policy: GroupPolicy, platform: GroupPlatform, original?: AdminGroup) {
  const { request_speed_selection_enabled, default_request_speed_tier, ...fields } = policy
  // When disabling per-key selection, the stored legacy switches still belong to the group.
  const useLegacyFast = request_speed_selection_enabled || original?.request_speed_selection_enabled ||
    !policy.openai_service_tier_policy
  const forceFast = useLegacyFast ? policy.force_openai_fast : policy.openai_service_tier_policy === 'force_fast'
  return {
    ...fields,
    ...(platform === 'openai' ? { request_speed_selection_enabled, default_request_speed_tier } : {}),
    force_openai_fast: normalizeGroupOpenAIFast(platform, forceFast),
    force_openai_ultrafast: normalizeGroupOpenAIFast(platform, policy.force_openai_ultrafast),
    free_openai_fast: normalizeGroupOpenAIFast(platform, policy.free_openai_fast),
    supported_model_scopes: normalizeSupportedModelScopesForPlatform(platform, policy.supported_model_scopes),
    reasoning_effort_mappings: reasoningEffortMappingsToAPI(policy.reasoning_effort_mappings),
    // The legacy default_mapped_model is independent and has no editor here. Omit it on update.
    messages_dispatch_model_config: platform === 'openai' ? messagesDispatchFormStateToConfig(policy) : undefined,
    // The update endpoint uses zero to clear an existing fallback.
    ...(original ? {
      fallback_group_id: policy.fallback_group_id ?? 0,
      fallback_group_id_on_invalid_request: policy.fallback_group_id_on_invalid_request ?? 0
    } : {})
  }
}
