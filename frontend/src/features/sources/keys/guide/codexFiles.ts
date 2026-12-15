import { buildCodexModelCatalogUrl } from '@/api/codex'
import type { GroupPlatform } from '@/types'
import { buildCodexApiKeyAuthConfig } from '@/utils/codexAuthConfig'
import { formatCodexReasoningEffortTomlLine, selectCodexConfigReasoningEffort } from '@/utils/codexCatalogConfig'
import type { GuideFile, GuideSettings } from './files'

const preferredModels: Partial<Record<GroupPlatform, string>> = {
  openai: 'gpt-6.1-sol',
  anthropic: 'claude-sonnet-4-6',
  gemini: 'gemini-2.5-pro',
  antigravity: 'claude-sonnet-4-6',
  grok: 'grok-4.5',
  kimi: 'kimi-k2.5',
  zhipu: 'glm-4.7',
  deepseek: 'deepseek-v4-pro',
  minimax: 'MiniMax-M3',
  opencode_go: 'glm-5.3',
  ollama_cloud: 'gpt-oss:120b',
  composite: 'gpt-6.1-sol'
}

const labels: Record<GroupPlatform, string> = {
  anthropic: 'Anthropic',
  openai: 'OpenAI',
  gemini: 'Gemini',
  antigravity: 'Antigravity',
  grok: 'Grok',
  kimi: 'Kimi',
  zhipu: 'Zhipu',
  deepseek: 'DeepSeek',
  minimax: 'MiniMax',
  opencode_go: 'OpenCode',
  typesafe: 'TypeSafe / Jev',
  command_code: 'Command Code',
  cline: 'Cline',
  ollama_cloud: 'Ollama Cloud',
  composite: 'Composite'
}

export const catalogFilename = 'codex-models.json'

function codexDirectory(windows: boolean): string {
  return windows ? '%userprofile%\\.codex' : '~/.codex'
}

export function catalogFilePath(windows: boolean): string {
  return joinConfigPath(codexDirectory(windows), catalogFilename, windows)
}

function joinConfigPath(dir: string, file: string, windows: boolean): string {
  if (!windows) return `${dir}/${file}`
  return `${dir}\\${file}`
}

function escapeTomlBasicString(value: string): string {
  return value.replace(/\\/g, '\\\\').replace(/"/g, '\\"')
}

export function codexFiles(settings: GuideSettings, baseUrl: string): GuideFile[] {
  const { platform, shell, client, apiKey, authMode, catalogMode, models, t } = settings
  const preferred = preferredModels[platform] || ''
  const selectedModel = models.find(entry => entry.slug === preferred) ?? models[0]
  const model = selectedModel?.slug || preferred
  const isWindows = shell === 'windows' || shell === 'cmd' || shell === 'powershell'
  const configDir = codexDirectory(isWindows)
  // Codex expands ~/ on every OS. %userprofile% is only for the displayed path.
  const localCatalog = catalogMode === 'file' ? `model_catalog_json = "${catalogFilePath(false)}"\n` : ''
  const remoteCatalog = catalogMode === 'remote'
    ? `model_catalog_url = "${escapeTomlBasicString(buildCodexModelCatalogUrl(baseUrl))}"\n`
    : ''
  const discovery = catalogMode === 'remote' ? 'api_key_model_discovery = true\n' : ''

  if (platform === 'openai') {
    const reasoningEffortLine = formatCodexReasoningEffortTomlLine(selectCodexConfigReasoningEffort(selectedModel))
    const ws = client === 'codex-ws'
    const auth = authMode === 'api-key' ? buildCodexApiKeyAuthConfig(apiKey) : 'requires_openai_auth = true'
    const configContent = `model_provider = "OpenAI"
model = "${model}"
review_model = "${model}"
web_search = "live"
${reasoningEffortLine}${localCatalog}
[sandbox_workspace_write]
network_access = true

[model_providers.OpenAI]
name = "OpenAI"
base_url = "${baseUrl}"
${remoteCatalog}wire_api = "responses"
${ws ? 'supports_websockets = true\n' : ''}${auth}

[features]
${discovery}${authMode === 'api-key' ? 'image_generation = true\n' : ''}${ws ? 'responses_websockets_v2 = true\n' : ''}goals = true`

    const files: GuideFile[] = [
      {
        path: `${configDir}/config.toml`,
        content: configContent,
        hint: t('keys.useKeyModal.openai.configTomlHint')
      }
    ]

    if (authMode === 'legacy') {
      files.push({
        path: `${configDir}/auth.json`,
        content: JSON.stringify({ OPENAI_API_KEY: apiKey }, null, 2)
      })
    }

    return files
  }

  const envPath = isWindows ? 'PowerShell' : 'Terminal'
  const envContent = isWindows
    ? `$env:SUB2API_API_KEY="${apiKey}"`
    : `export SUB2API_API_KEY="${apiKey}"`
  const path = joinConfigPath(configDir, 'config.toml', isWindows)
  if (platform === 'grok') {
    const configContent = `# Codex CLI → Sub2API Grok group
# Docs: Codex config reference (model_providers.*, wire_api = "responses")
#
# Text models only. Image/video: grok-imagine-image / grok-imagine-video on media endpoints.
# Switch model: grok-4.5 | grok-4.3 | grok-build-0.1 | grok-4.20-multi-agent-0309 (text / web_search)

model_provider = "sub2api"
model = "${model}"
${localCatalog}# Optional:
# review_model = "${model}"
# model_reasoning_effort = "medium"
# model_context_window = 500000

[model_providers.sub2api]
name = "Sub2API Grok"
base_url = "${baseUrl}"
${remoteCatalog}# Prefer env_key (variable NAME). Do not combine with experimental_bearer_token.
env_key = "SUB2API_API_KEY"
# Fallback only if you cannot set env (discouraged — keeps secret on disk):
# experimental_bearer_token = "${apiKey}"
wire_api = "responses"
# API-key providers: do not require ChatGPT OAuth login
requires_openai_auth = false
# Grok/Sub2API path is HTTP/SSE; disable WS (Codex may otherwise try WebSocket first)
supports_websockets = false

${catalogMode === 'remote' ? '[features]\napi_key_model_discovery = true\n\n# Optional:' : '# Optional:\n# [features]'}
# goals = true`

    return [
      { path: envPath, content: envContent },
      { path, content: configContent, hint: t('keys.useKeyModal.grok.codexConfigTomlHint') }
    ]
  }

  const label = labels[platform]

  const configContent = `# Codex CLI -> Sub2API ${label} group
model_provider = "sub2api"
model = "${model}"
review_model = "${model}"
${localCatalog}
[model_providers.sub2api]
name = "Sub2API ${label}"
base_url = "${baseUrl}"
${remoteCatalog}env_key = "SUB2API_API_KEY"
wire_api = "responses"
requires_openai_auth = false
supports_websockets = false${catalogMode === 'remote' ? '\n\n[features]\napi_key_model_discovery = true' : ''}`

  return [
    { path: envPath, content: envContent },
    {
      path,
      content: configContent,
      hint: t(
        platform === 'deepseek' || platform === 'minimax' || platform === 'composite'
          ? `keys.useKeyModal.${platform}.codexConfigTomlHint`
          : 'keys.useKeyModal.routedCodex.configTomlHint'
      )
    }
  ]
}
