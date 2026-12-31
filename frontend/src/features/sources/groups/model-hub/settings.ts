import type { HubModel } from './api'

const media = ['inputs', 'max_input', 'max_images', 'resolutions', 'aspect_ratios', 'qualities']
const language = ['inputs', 'max_input', 'max_images']
const encoder = new TextEncoder()
const fields: Record<string, string[]> = {
  image: [...media, 'sizes', 'formats'],
  video: [...media, 'sizes', 'durations', 'frames', 'max_videos', 'max_audios', 'generate_audio'],
  speech: ['max_input', 'voices', 'formats', 'min_speed', 'max_speed'],
  transcription: ['max_input', 'formats'],
  decisions: language,
  embeddings: [...language, 'formats'],
  rerank: language,
  text: [...language, 'max_tokens', 'stream']
}

const formats: Record<string, string[]> = {
  image: ['png', 'jpeg', 'webp'],
  speech: ['mp3', 'pcm', 'wav', 'flac', 'opus'],
  transcription: ['wav', 'mp3', 'flac', 'm4a', 'ogg', 'webm', 'aac'],
  embeddings: ['float', 'base64']
}

interface Field {
  key: string
  kind: 'toggle' | 'list' | 'number'
  options?: (string | number)[]
  min?: number
  max?: number
}

// Only the original discovery snapshot can authorize higher reference counts.
function supportsExtendedReferences(model: HubModel) {
  const source = model.discovered_params
  return model.capability === 'video' &&
    ['text', 'image', 'video', 'audio'].every(kind => source?.inputs?.includes(kind)) &&
    ['first_frame', 'last_frame'].every(frame => source?.frames?.includes(frame)) &&
    ['video_tokens', 'video_tokens_with_video_input'].every(key => {
      const value = model.pricing?.[key]
      return typeof value === 'string' && /^\d{1,16}(?:\.\d{1,32})?$/.test(value) && /[1-9]/.test(value)
    })
}

export function paramFields(model: HubModel): Field[] {
  const known = model.discovered_params ?? {}
  const options: Record<string, string[]> = {
    inputs: model.capability === 'video' ? ['text', 'image', 'video', 'audio'] : ['text', 'image'],
    frames: ['first_frame', 'last_frame'],
    formats: formats[model.capability],
    qualities: model.capability === 'video' ? ['low', 'high'] : ['auto', 'low', 'medium', 'high', 'xhigh', 'max']
  }
  const extended = supportsExtendedReferences(model)
  const numeric: Record<string, number> = {
    max_images: extended ? 30 : 8, max_videos: extended ? 10 : 4, max_audios: extended ? 10 : 4, max_tokens: 131072,
    max_input: model.capability === 'transcription' ? 25 * 1024 * 1024
      : ['speech', 'image', 'video'].includes(model.capability) ? 32000 : 1000000
  }
  const result: Field[] = []
  for (const key of fields[model.capability] ?? []) {
    if (key === 'frames' && !known.frames?.length && !known.inputs?.includes('image')) continue
    const limit = known[key]
    if (key === 'generate_audio' || key === 'stream') {
      if (limit === true) result.push({ key, kind: 'toggle' })
    } else if (key === 'min_speed' || key === 'max_speed') {
      if (known.min_speed && known.max_speed) {
        result.push({ key, kind: 'number', min: Math.max(0.25, Number(known.min_speed)), max: Math.min(4, Number(known.max_speed)) })
      }
    } else if (key in numeric) {
      const min = key === 'max_images' && known.min_images ? Number(known.min_images) : 1
      result.push({ key, kind: 'number', min, max: Math.min(Number(limit) || Infinity, numeric[key]) })
    } else if (key !== 'sizes' || known.allow_size || known.sizes?.length) {
      result.push({ key, kind: 'list', options: Array.isArray(limit) && limit.length ? limit : options[key] })
    }
  }
  return result
}

export function validField(model: HubModel, field: Field) {
  const value = model.params?.[field.key]
  if (value == null) return true
  if (field.kind === 'toggle') return typeof value === 'boolean'
  if (field.kind === 'number') {
    return typeof value === 'number' && (field.key.endsWith('_speed') || Number.isInteger(value)) &&
      value >= field.min! && value <= field.max!
  }
  const allowed = new Set(field.options)
  const limits: Record<string, number> = { durations: 121, sizes: 128, voices: 2048 }
  return Array.isArray(value) && value.length > 0 && value.length <= (limits[field.key] ?? 64) &&
    new Set(value).size === value.length && value.every((v, index) => {
      if (allowed.size && !allowed.has(v)) return false
      if (field.key === 'durations') {
        // The first entry is used when a request omits duration. It must be fixed.
        if (v === -1) return index > 0 && allowed.has(-1)
        return Number.isInteger(v) && v > 0 && v <= 120
      }
      if (typeof v !== 'string') return false
      if (field.key === 'sizes') {
        return /^[1-9]\d{0,3}x[1-9]\d{0,3}$/.test(v) && v.split('x').every(d => Number(d) <= 8192)
      }
      return /^[\p{L}\p{Nd} _.:()+-]+$/u.test(v) && encoder.encode(v).length <= 128
    })
}

export function validParams(model: HubModel) {
  const p = model.params ?? {}
  const required = model.discovered_params?.required_inputs
  if (model.capability !== 'transcription' && p.inputs?.length && !p.inputs.includes('text')) return false
  if (Array.isArray(required) && required.some(input => !p.inputs?.includes(input) &&
    !(input === 'image' && p.frames?.includes('first_frame')))) return false
  if (Number(p.min_images) > 0 && !p.inputs?.includes('image')) return false
  if (Number(p.min_speed) > Number(p.max_speed)) return false
  return paramFields(model).every(field => validField(model, field))
}

// Match the decimal reservation contract without converting the value sent to the server.
export function validCeiling(value: string) {
  if (typeof value !== 'string' || value.length > 24 || !/^\d+(\.\d{1,12})?$/.test(value)) return false
  const [whole, fraction = ''] = value.split('.')
  return /[1-9]/.test(value) && (Number(whole) < 1000000 || (Number(whole) === 1000000 && !/[1-9]/.test(fraction)))
}

export function ready(model: HubModel) {
  return !!model.available && !!model.verified && validCeiling(model.max_cost) && validParams(model)
}
