import type { GroupPlatform } from '@/types'
import type { CodexCatalogModel } from '@/utils/codexCatalogConfig'
import { codexFiles } from './codexFiles'
import { openCodeFile } from './openCode'
import {
  generateAnthropicFiles, generateGeminiCliContent, generateGrokClaudeFiles,
  generateGrokFiles, generateSystemOneCurl
} from './shellFiles'

export interface GuideSettings {
  platform: GroupPlatform
  apiKey: string
  baseUrl: string
  client: string
  shell: string
  authMode: 'legacy' | 'api-key'
  catalogMode: 'remote' | 'file'
  models: CodexCatalogModel[]
  t: (key: string) => string
}

export interface GuideFile {
  path: string
  content: string
  hint?: string
  highlighted?: string
}

export function guideFiles(settings: GuideSettings): GuideFile[] {
  const { baseUrl, platform, client } = settings
  const baseRoot = baseUrl.replace(/\/v1\/?$/, '').replace(/\/+$/, '')
  const ensureV1 = (value: string) => {
    const trimmed = value.replace(/\/+$/, '')
    return trimmed.endsWith('/v1') ? trimmed : `${trimmed}/v1`
  }
  const apiBase = ensureV1(baseRoot)
  if (client === 'opencode') {
    switch (platform) {
      case 'anthropic':
        return [openCodeFile(settings, 'anthropic', apiBase)]
      case 'grok':
        return [openCodeFile(settings, 'grok', apiBase)]
      case 'gemini':
        return [openCodeFile(settings, 'gemini', baseRoot.endsWith('/v1beta') ? baseRoot : `${baseRoot}/v1beta`)]
      case 'antigravity':
        return [
          openCodeFile(settings, 'antigravity-claude', `${baseRoot}/antigravity/v1`, 'opencode.json (Claude)'),
          openCodeFile(settings, 'antigravity-gemini', `${baseRoot}/antigravity/v1beta`, 'opencode.json (Gemini)')
        ]
      default:
        return [openCodeFile(settings, 'openai', apiBase)]
    }
  }

  if (client === 'codex' || client === 'codex-ws') return codexFiles(settings, apiBase)

  switch (platform) {
    case 'typesafe':
      return [generateSystemOneCurl(settings, baseRoot)]
    case 'gemini':
      return [generateGeminiCliContent(settings, baseUrl)]
    case 'antigravity':
      return client === 'gemini'
        ? [generateGeminiCliContent(settings, `${baseUrl}/antigravity`)]
        : generateAnthropicFiles(settings, `${baseUrl}/antigravity`)
    case 'grok':
      return client === 'claude' ? generateGrokClaudeFiles(settings, baseRoot) : generateGrokFiles(settings, apiBase)
    case 'openai':
    case 'deepseek':
    case 'minimax':
    case 'composite':
    case 'ollama_cloud':
      // These clients append /v1/messages themselves.
      return generateAnthropicFiles(settings, baseRoot)
    default:
      return generateAnthropicFiles(settings, baseUrl)
  }
}
