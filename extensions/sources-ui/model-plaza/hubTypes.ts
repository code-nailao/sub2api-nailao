/** Shared published model metadata, with decimal amounts kept as strings. */
export interface ModelHubParams {
  durations?: number[]
  resolutions?: string[]
  aspect_ratios?: string[]
  frames?: string[]
  inputs?: string[]
  required_inputs?: string[]
  qualities?: string[]
  min_speed?: number
  max_speed?: number
  min_images?: number
  allow_size?: boolean
  generate_audio?: boolean
  voices?: string[]
  formats?: string[]
  sizes?: string[]
  max_images?: number
  max_videos?: number
  max_audios?: number
  max_tokens?: number
  max_input?: number
  stream?: boolean
  [key: string]: unknown
}

export interface ModelHubModel {
  id: string
  name?: string
  capability: string
  enabled: boolean
  verified?: boolean
  available?: boolean
  max_cost: string
  params?: ModelHubParams
  pricing?: Record<string, string>
}

export interface ModelHubGroup {
  icon?: string
  models: ModelHubModel[]
}

// Accept only the dedicated static directory, even if a stale response
// contains an absolute URL, path traversal, query or encoded separator.
export function safeHubIcon(icon?: string): string | undefined {
  return typeof icon === 'string' && /^\/ops-assets\/[A-Za-z0-9_-]+\.(?:svg|png)$/.test(icon)
    ? icon : undefined
}

const endpoints = new Map([
  ['image', '/v1/images/generations'],
  ['video', '/v1/videos'],
  ['speech', '/v1/audio/speech'],
  ['transcription', '/v1/audio/transcriptions'],
  ['decisions', '/v1/decisions'],
  ['embeddings', '/v1/embeddings'],
  ['rerank', '/v1/rerank'],
  ['text', '/v1/chat/completions']
])

export function hubEndpoint(capability: string): string | undefined {
  return endpoints.get(capability)
}
