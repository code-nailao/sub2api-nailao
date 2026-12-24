import type { GuideFile, GuideSettings } from './files'

const standard = { low: {}, medium: {}, high: {}, xhigh: {} }
const extended = { ...standard, max: {} }
const withNone = { none: {}, ...extended }

function responses(name: string, variants: Record<string, object>, context = 1050000, output = 128000) {
  return { name, limit: { context, output }, options: { store: false }, variants }
}

const openaiModels = {
  'gpt-6': responses('GPT-6 (Astra)', extended),
  'gpt-6-astra': responses('GPT-6 Astra', extended),
  'gpt-5.2': responses('GPT-5.2', standard, 400000),
  'gpt-5.6': responses('GPT-5.6 (Sol)', extended),
  'gpt-6.1-terra': responses('GPT-6.1 Terra', withNone),
  'gpt-6.3-astra': responses('GPT-6.3 Astra', extended),
  'gpt-6.2-sol': responses('GPT-6.2 Sol', extended),
  'gpt-6.2-astra': responses('GPT-6.2 Astra', extended),
  'gpt-6.1-sol': responses('GPT-6.1 Sol', extended),
  'gpt-6-sol': responses('GPT-6 Sol', withNone),
  'gpt-5.6-sol': responses('GPT-5.6 Sol', extended),
  'gpt-5.6-terra': responses('GPT-5.6 Terra', extended),
  'gpt-6-luna': responses('GPT-6 Luna', withNone),
  'gpt-5.6-luna': responses('GPT-5.6 Luna', extended),
  'gpt-5.5': responses('GPT-5.5', standard),
  'gpt-5.4': responses('GPT-5.4', standard),
  'gpt-5.4-mini': responses('GPT-5.4 Mini', standard, 400000),
  'gpt-5.3-codex-spark': responses('GPT-5.3 Codex Spark', standard, 128000, 32000),
  'codex-mini-latest': responses('Codex Mini', { low: {}, medium: {}, high: {} }, 200000, 100000)
}

const modalities = { input: ['text', 'image', 'pdf'], output: ['text'] }
const imageModalities = { input: ['text', 'image'], output: ['image'] }
const thinking = { budgetTokens: 24576, type: 'enabled' }
const adaptive = { type: 'adaptive' }
const flash = { limit: { context: 1048576, output: 65536 }, modalities }
const thinkingFlash = { ...flash, options: { thinking } }
const imageFlash = { ...thinkingFlash, modalities: imageModalities }

const geminiModels = {
  'gemini-2.0-flash': { name: 'Gemini 2.0 Flash', ...flash },
  'gemini-2.5-flash': { name: 'Gemini 2.5 Flash', ...flash },
  'gemini-2.5-pro': { name: 'Gemini 2.5 Pro', ...thinkingFlash, limit: { context: 2097152, output: 65536 } },
  'gemini-3.5-flash': { name: 'Gemini 3.5 Flash', ...flash },
  'gemini-3-flash-preview': { name: 'Gemini 3 Flash Preview', ...flash },
  'gemini-3-pro-preview': { name: 'Gemini 3 Pro Preview', ...thinkingFlash },
  'gemini-3.1-pro-preview': { name: 'Gemini 3.1 Pro Preview', ...thinkingFlash }
}

const antigravityGeminiModels = {
  'gemini-2.5-flash': { name: 'Gemini 2.5 Flash', ...flash, options: { thinking: { ...thinking, type: 'disable' } } },
  'gemini-2.5-flash-lite': { name: 'Gemini 2.5 Flash Lite', ...thinkingFlash },
  'gemini-2.5-flash-thinking': { name: 'Gemini 2.5 Flash (Thinking)', ...thinkingFlash },
  'gemini-3-flash': { name: 'Gemini 3 Flash', ...thinkingFlash },
  'gemini-3.1-pro-low': { name: 'Gemini 3.1 Pro Low', ...thinkingFlash },
  'gemini-3.1-pro-high': { name: 'Gemini 3.1 Pro High', ...thinkingFlash },
  'gemini-2.5-flash-image': { name: 'Gemini 2.5 Flash Image', ...imageFlash },
  'gemini-3.1-flash-image': { name: 'Gemini 3.1 Flash Image', ...imageFlash }
}

const fable = { limit: { context: 1048576, output: 128000 }, modalities, options: { thinking: adaptive } }
const antigravityClaudeModels = {
  'claude-fable-5-1': { name: 'Claude Fable 5.1', ...fable },
  'claude-fable-5': { name: 'Claude Fable 5', ...fable },
  'claude-opus-4-6-thinking': {
    name: 'Claude 4.6 Opus (Thinking)', limit: { context: 200000, output: 128000 }, modalities, options: { thinking }
  },
  'claude-sonnet-4-6': {
    name: 'Claude 4.6 Sonnet', limit: { context: 200000, output: 64000 }, modalities, options: { thinking }
  }
}

function adaptiveClaude(name: string, effort = 'high') {
  return {
    name, limit: { context: 1000000, output: 128000 }, modalities,
    options: { thinking: adaptive, effort },
    variants: Object.fromEntries(Object.keys(extended).map(level => [level, { effort: level }]))
  }
}

const anthropicModels = {
  'claude-fable-5-2': adaptiveClaude('Claude Fable 5.2'),
  'claude-mythos-5-2': adaptiveClaude('Claude Mythos 5.2'),
  'claude-opus-5-6': adaptiveClaude('Claude Opus 5.6', 'medium'),
  'claude-sonnet-5-6': adaptiveClaude('Claude Sonnet 5.6', 'medium'),
  'claude-opus-5-5': adaptiveClaude('Claude Opus 5.5', 'medium'),
  'claude-sonnet-5-5': adaptiveClaude('Claude Sonnet 5.5')
}

const grokModels = {
  'grok-4.5': { name: 'Grok 4.5', limit: { context: 500000, output: 64000 } },
  'grok-build-0.1': { name: 'Grok Build 0.1', limit: { context: 256000, output: 64000 } },
  'grok-4.20-multi-agent-0309': { name: 'Grok 4.20 Multi Agent (text / web_search)', limit: { context: 1000000, output: 64000 } },
  'grok-4.3': { name: 'Grok 4.3', limit: { context: 1000000, output: 64000 } },
  'grok-composer-2.5-fast': { name: 'Grok Composer 2.5 Fast', limit: { context: 500000, output: 64000 } }
}

const providers = {
  openai: { models: openaiModels },
  anthropic: { npm: '@ai-sdk/anthropic', models: anthropicModels },
  gemini: { npm: '@ai-sdk/google', models: geminiModels },
  'antigravity-claude': { npm: '@ai-sdk/anthropic', name: 'Antigravity (Claude)', models: antigravityClaudeModels },
  'antigravity-gemini': { npm: '@ai-sdk/google', name: 'Antigravity (Gemini)', models: antigravityGeminiModels },
  grok: { npm: '@ai-sdk/openai-compatible', name: 'Grok via Sub2API', models: grokModels }
}

export function openCodeFile(
  { apiKey, t }: GuideSettings,
  platform: keyof typeof providers,
  baseURL: string,
  path = 'opencode.json'
): GuideFile {
  const agent = platform === 'openai'
    ? { build: { options: { store: false } }, plan: { options: { store: false } } }
    : undefined
  const content = JSON.stringify({
    provider: { [platform]: { options: { baseURL, apiKey }, ...providers[platform] } },
    agent,
    $schema: 'https://opencode.ai/config.json'
  }, null, 2)
  return { path, content, hint: t('keys.useKeyModal.opencode.hint') }
}
