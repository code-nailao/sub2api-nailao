import { describe, expect, it } from 'vitest'
import type { ModelPlazaGroup, PlazaModel, PlazaToolPricing } from '@/api/modelPlaza'
import type { UserPricingInterval } from '../../../../../../extensions/sources-ui/model-plaza/types'
import { buildPlazaRows } from '../plazaDisplay'
import { buildPlazaCsv, buildPlazaJson, buildPlazaMarkdown } from '../plazaExport'
import { buildPlazaToolRows } from '../../../../../../extensions/sources-ui/model-plaza/plazaTools'

function model(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'gpt-test',
    platform: 'openai',
    pricing: {
      billing_mode: 'token',
      input_price: 5e-6,
      output_price: 3e-5,
      cache_write_price: null,
      cache_read_price: 5e-7,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: [
        {
          min_tokens: 0,
          max_tokens: 272000,
          tier_label: '≤272K',
          input_price: 5e-6,
          output_price: 3e-5,
          cache_write_price: null,
          cache_read_price: 5e-7,
          per_request_price: null
        },
        {
          min_tokens: 272000,
          max_tokens: null,
          tier_label: '>272K',
          input_price: 1e-5,
          output_price: 4.5e-5,
          cache_write_price: null,
          cache_read_price: 1e-6,
          per_request_price: null
        }
      ]
    },
    official_pricing: null,
    ...overrides
  }
}

function group(overrides: Partial<ModelPlazaGroup> = {}): ModelPlazaGroup {
  return {
    id: 1,
    name: 'Group, A',
    description: '',
    platform: 'openai',
    subscription_type: 'standard',
    rate_multiplier: 0.035,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    long_context_pricing_enabled: true,
    models: [model()],
    ...overrides
  }
}

/** 最小 CSV 解析：支持双引号包裹和 "" 转义，够验证导出格式。 */
function parseRow(line: string): string[] {
  const cells: string[] = []
  let cell = ''
  let quoted = false
  for (let i = 0; i < line.length; i += 1) {
    const ch = line[i]
    if (quoted) {
      if (ch === '"' && line[i + 1] === '"') {
        cell += '"'
        i += 1
      } else if (ch === '"') {
        quoted = false
      } else {
        cell += ch
      }
    } else if (ch === '"') {
      quoted = true
    } else if (ch === ',') {
      cells.push(cell)
      cell = ''
    } else {
      cell += ch
    }
  }
  cells.push(cell)
  return cells
}

function linesOf(csv: string): string[][] {
  return csv.replace(/^\uFEFF/, '').split('\r\n').map(parseRow)
}

describe('buildPlazaCsv', () => {
  it('writes one row per context tier for the current price lens', () => {
    const rows = buildPlazaRows([group()], 'all')
    const lines = linesOf(buildPlazaCsv(rows, 'view'))

    expect(lines).toHaveLength(3) // header + two tiers
    expect(lines[0][0]).toBe('platform')
    expect(lines[0][1]).toBe('model')

    const paid = lines[1]
    expect(paid[1]).toBe('gpt-test')
    expect(paid[6]).toBe('≤272K')
    expect(Number(paid[7])).toBeCloseTo(0.175) // 5e-6 × 0.035 × 1M
    expect(Number(paid[8])).toBeCloseTo(1.05)
    expect(lines[2][6]).toBe('>272K')
    expect(Number(lines[2][7])).toBeCloseTo(0.35)
  })

  it('exports every group when asked for the full matrix', () => {
    const rows = buildPlazaRows(
      [
        group({ id: 1, name: 'Group, A', rate_multiplier: 0.035 }),
        group({ id: 2, name: 'Group B', rate_multiplier: 0.07 })
      ],
      'all'
    )
    const csv = buildPlazaCsv(rows, 'all-groups')
    const lines = linesOf(csv)

    expect(lines).toHaveLength(5) // header + 2 tiers × 2 groups
    const groups = lines.slice(1).map((line) => line[2])
    expect(new Set(groups)).toEqual(new Set(['Group, A', 'Group B']))
  })

  it('starts with a BOM so Excel reads UTF-8', () => {
    expect(buildPlazaCsv([], 'view').startsWith('\uFEFF')).toBe(true)
  })
})

function records(csv: string): Record<string, string>[] {
  const [header, ...rows] = linesOf(csv)
  return rows.map(row => Object.fromEntries(header.map((key, i) => [key, row[i]])))
}

describe('complete price export', () => {
  it.each([undefined, 'CREDIT', 'CNY', 'USD'] as const)('keeps numeric prices unchanged for %s and defaults legacy responses to credit', (currency) => {
    const m = model({ pricing_currency: currency, name: 'glm-test', pricing: { ...model().pricing!, intervals: [] } })
    const response = { description: '', groups: [group({ models: [m], rate_multiplier: 0.2 })] }
    const [row] = records(buildPlazaCsv(buildPlazaRows(response.groups, 'all'), 'all-groups'))
    expect(row.currency).toBe(currency ?? 'CREDIT')
    expect(row.unit).toBe(`${(currency ?? 'CREDIT').toLowerCase()}_per_1m_tokens`)
    expect(row.input_base).toBe('5')
    expect(row.input_paid).toBe('1')
    const json = JSON.parse(buildPlazaJson(response))
    expect(json.groups[0].models[0].pricing_currency).toBe(currency ?? 'CREDIT')
    expect(json.groups[0].models[0].pricing.input_price).toBe(5e-6)
    expect(json.conventions.credit_unit).toContain('not USD')
    expect(buildPlazaMarkdown(response)).toContain('不表示美元，不做汇率换算，充值折算依站点规则')
  })

  it('does not derive official 1h or 12h cache prices from a 5m interval price', () => {
    const iv = { ...model().pricing!.intervals[0], cache_write_price: 3e-6, cache_write_1h_price: null,
      cache_write_12h_price: null, input_price: null, input_multiplier: 9 }
    const extra = { ...iv, min_tokens: 500000, max_tokens: null, tier_label: 'unmatched-reference' }
    const m = model({ official_pricing: { input_price: 1e-6, output_price: 2e-6,
      cache_write_price: null, cache_write_1h_price: null, cache_write_12h_price: null,
      cache_read_price: null, intervals: [iv, extra] } })
    const response = { description: '', groups: [group({ models: [m] })] }
    const rows = records(buildPlazaCsv(buildPlazaRows(response.groups, 'all'), 'all-groups'))
    const refs = rows.filter(row => row.cache_write_official !== '')
    expect(refs).toHaveLength(2)
    expect(refs.every(row => row.cache_write_official === '3' && row.cache_write_1h_official === '' && row.cache_write_12h_official === '')).toBe(true)
    expect(refs.every(row => row.input_official === '1')).toBe(true)
    const markdown = buildPlazaMarkdown(response)
    expect(markdown).toContain('$3 | — | —')
    const json = JSON.parse(buildPlazaJson(response))
    expect(json.price_rows.filter((row: Record<string, string>) => row.cache_write_official === '3').every((row: Record<string, string>) => row.cache_write_1h_official === '')).toBe(true)
  })

  it('keeps CNY customer prices and USD references separate, preserving zero and missing values', () => {
    const m = model({
      name: 'domestic-test', pricing_currency: 'CNY',
      pricing: { ...model().pricing!, intervals: [], input_price: 2e-6, output_price: 0, cache_write_price: null,
        cache_write_1h_price: 4e-6, cache_write_12h_price: 8e-6, image_input_price: 3e-6 },
      official_pricing: { currency: 'USD', input_price: 0.5e-6, output_price: 2e-6, cache_write_price: null,
        cache_read_price: 0, cache_write_1h_price: 1e-6, source_url: 'https://example.com/prices' }
    })
    const [row] = records(buildPlazaCsv(buildPlazaRows([group({ rate_multiplier: 0.2, models: [m] })], 'all'), 'all-groups'))
    expect(row.currency).toBe('CNY')
    expect(row.unit).toBe('cny_per_1m_tokens')
    expect(row.official_currency).toBe('USD')
    expect(row.official_unit).toBe('usd_per_1m_tokens')
    expect(row.input_base).toBe('2')
    expect(row.input_paid).toBe('0.4')
    expect(row.output_paid).toBe('0')
    expect(row.cache_write_paid).toBe('')
    expect(row.cache_read_official).toBe('0')
    expect(row.cache_write_12h_paid).toBe('1.6')
    expect(row.image_input_paid).toBe('0.6')
  })

  it('does not invent a matching official tier and includes mismatched official tiers separately', () => {
    const m = model({ official_pricing: { currency: 'USD', input_price: 2e-6, output_price: 4e-6,
      cache_read_price: null, cache_write_price: null,
      intervals: [{ min_tokens: 0, max_tokens: 1000, input_price: 2e-6, output_price: 4e-6,
        cache_read_price: null, cache_write_price: null, per_request_price: null }]
    } })
    const rows = records(buildPlazaCsv(buildPlazaRows([group({ models: [m] })], 'all'), 'all-groups'))
    expect(rows.filter(row => row.row_kind === 'model').every(row => row.input_official === '')).toBe(true)
    expect(rows.filter(row => row.row_kind === 'official_reference')).toMatchObject([
      { input_official: '2', max_tokens: '1000', input_paid: '', price_basis: 'official_reference_only; not a customer charge' }
    ])
  })

  it.each(['image', 'video'] as const)('exports every %s tier with its independent multiplier', (mode) => {
    const m = model({ pricing: { ...model().pricing!, billing_mode: mode, per_request_price: null,
      image_input_price: 99, intervals: [
        { min_tokens: 0, max_tokens: null, tier_label: 'small', input_price: null, output_price: null,
          cache_write_price: null, cache_read_price: null, per_request_price: 0 },
        { min_tokens: 0, max_tokens: null, tier_label: 'large', input_price: null, output_price: null,
          cache_write_price: null, cache_read_price: null, per_request_price: 0.5 }
      ] } })
    const g = group({ models: [m], rate_multiplier: 0.1, image_rate_independent: true, image_rate_multiplier: 3,
      video_rate_independent: true, video_rate_multiplier: 4 })
    const rows = records(buildPlazaCsv(buildPlazaRows([g], 'all'), 'all-groups'))
    expect(rows.map(row => row.context_tier)).toEqual(['small', 'large'])
    expect(rows.every(row => row.unit === `credit_per_${mode}`)).toBe(true)
    expect(rows.map(row => row.per_request_paid)).toEqual(['0', mode === 'image' ? '1.5' : '2'])
    expect(rows.every(row => row.input_base === '')).toBe(true)
    const missing = model({ pricing: { ...m.pricing!, intervals: [], per_request_price: null } })
    expect(records(buildPlazaCsv(buildPlazaRows([group({ models: [missing] })], 'all'), 'all-groups'))[0].per_request_paid).toBe('')
  })

  it('preserves interval image prices with explicit zero and null fallback in all formats', () => {
    const imageTier: UserPricingInterval & { image_input_price: number | null; image_output_price: number | null } = {
      min_tokens: 0, max_tokens: 272000, tier_label: 'image-tier', input_price: 2e-6, output_price: 4e-6,
      cache_write_price: null, cache_read_price: null, per_request_price: null,
      image_input_price: 0, image_output_price: null
    }
    const extraTier = { ...imageTier, min_tokens: 500000, max_tokens: null, tier_label: 'extra-tier', image_input_price: 9e-6 }
    const m = model({ official_pricing: {
      currency: 'CNY', input_price: 1e-6, output_price: 2e-6, image_input_price: 5e-6, image_output_price: 7e-6,
      cache_write_price: null, cache_read_price: null, intervals: [imageTier, extraTier]
    } })
    const response = { description: '', groups: [group({ models: [m] })] }
    const rows = records(buildPlazaCsv(buildPlazaRows(response.groups, 'all'), 'all-groups'))
    expect(rows.find(row => row.context_tier === '≤272K')).toMatchObject({ image_input_official: '0', image_output_official: '7' })
    expect(rows.find(row => row.row_kind === 'official_reference')).toMatchObject({ image_input_official: '9', image_output_official: '7' })
    const json = JSON.parse(buildPlazaJson(response))
    expect(json.groups[0].models[0].official_pricing.intervals[0].image_output_price).toBeNull()
    expect(json.conventions.service_tiers).toContain('Do not infer 1x')
    const markdown = buildPlazaMarkdown(response)
    expect(markdown).toContain('¥0 | ¥7')
    expect(markdown).toContain('¥9 | ¥7')
    expect(markdown).toContain('Fast / Flex / Ultra Fast')
  })

  it('exports fixed tool prices in their own units without multiplying group or personal rates', () => {
    const g = group({ rate_multiplier: 0.1, user_rate_multiplier: 0.05, peak_rate_enabled: true, peak_rate_multiplier: 3,
      models: [], tool_pricing: [
        { tool: 'search', price: 1.5, unit: 'per_1k_requests', currency: 'CNY' },
        { tool: 'asr', price: 0.234, unit: 'per_hour', currency: 'CNY' }
      ] })
    const rows = records(buildPlazaCsv([], 'all-groups', buildPlazaToolRows([g])))
    expect(rows).toMatchObject([
      { model: 'deepseek-tools-search', effective_rate: '1', tool_price: '1.5', unit: 'cny_per_1k_requests', tool_method: 'POST', tool_endpoint: '/v1/tools/search' },
      { model: 'deepseek-tools-asr', effective_rate: '1', tool_price: '0.234', unit: 'cny_per_hour', tool_method: 'POST', tool_endpoint: '/v1/tools/asr' }
    ])
  })

  it('exports base, resolved rate and final price once in every tool format', () => {
    const g = group({ rate_multiplier: 2, user_rate_multiplier: 0.5, models: [], tool_pricing: [
      { tool: 'search', base_price: 6, rate_multiplier: 0.5, price: 3, unit: 'per_1k_requests', currency: 'CNY' },
      { tool: 'ocr', base_price: 0, rate_multiplier: 0.5, price: 0, unit: 'per_1k_pages', currency: 'CNY' }
    ] })
    const rows = records(buildPlazaCsv([], 'all-groups', buildPlazaToolRows([g])))
    expect(rows).toMatchObject([
      { effective_rate: '0.5', tool_price: '3', tool_base_price: '6' },
      { effective_rate: '0.5', tool_price: '0', tool_base_price: '0' }
    ])
    const response = { description: '', groups: [g] }
    const opts = { generatedAt: '2026-01-01T00:00:00Z', sourceUrl: 'https://example.com/api/v1/model-plaza' }
    expect(JSON.parse(buildPlazaJson(response, opts)).price_rows).toMatchObject(rows)
    expect(buildPlazaMarkdown(response, opts)).toMatch(/deepseek-tools-search .*6.*0.5×.*3.*per_1k_requests/)
  })

  const integrationPrices: PlazaToolPricing[] = [
    { tool: 'search', price: 0, unit: 'per_1k_requests', currency: 'CNY' },
    { tool: 'fetch', price: 0, unit: 'per_1k_requests', currency: 'CNY' },
    { tool: 'ocr', price: 0, unit: 'per_1k_pages', currency: 'CNY' },
    { tool: 'asr', price: 0, unit: 'per_hour', currency: 'CNY' },
    { tool: 'tts', price: 0, unit: 'per_10k_chars', currency: 'CNY' }
  ]

  it('omits the tool integration guide when no tool is offered', () => {
    const response = { description: '', groups: [group()] }
    expect(JSON.parse(buildPlazaJson(response))).not.toHaveProperty('tool_integration')
    expect(buildPlazaMarkdown(response)).not.toContain('## DeepSeek 工具接入')
  })

  it('exports one credential-free call example per offered tool across groups', () => {
    const response = { description: '', groups: [
      group({ id: 1, models: [], tool_pricing: integrationPrices }),
      group({ id: 2, models: [], tool_pricing: [integrationPrices[2]] })
    ] }
    const { tool_integration: guide } = JSON.parse(buildPlazaJson(response))
    const markdown = buildPlazaMarkdown(response)
    expect(guide.authorization).toBe('Bearer $YOUR_API_KEY')
    expect(guide.base_url).toBe('$YOUR_MAIN_ORIGIN')
    expect(guide.tools.map(({ tool }: { tool: string }) => tool)).toEqual(['search', 'fetch', 'ocr', 'asr', 'tts'])
    expect(markdown.match(/^## DeepSeek 工具接入$/gm)).toHaveLength(1)
    expect(markdown).toContain('真实模型')
    expect(markdown.match(/^### 调用方式$/gm)).toHaveLength(1)
    expect(markdown.match(/^### 计费说明$/gm)).toHaveLength(1)
    expect(markdown.match(/使用对应分组的 API Key 请求下方接口。/g)).toHaveLength(1)
    expect(markdown.match(/表中价格已包含适用倍率，按实际用量计费。直接调用仅收取工具费用，在模型对话中使用时另计模型费用。/g)).toHaveLength(1)
    expect(markdown.match(/请勿把它填入模型名字段/g)).toHaveLength(1)
    expect(markdown).not.toMatch(/旧固定|旧报价|固定价|历史兼容/)
    const json = JSON.parse(buildPlazaJson(response))
    expect(json.conventions.fixed_tools).toContain('Direct calls incur only tool charges.')
    expect(json.conventions.tool_requests).toContain('model name field')
    expect(JSON.stringify(json)).not.toMatch(/legacy|for compatibility|final_fixed_price/i)
    expect(buildPlazaCsv([], 'all-groups', buildPlazaToolRows(response.groups))).not.toContain('final_fixed_price')
    expect(markdown).toContain('「DeepSeek 工具注入」开关只控制对话是否自动添加联网工具')
    expect(markdown).toContain('最多 10000 个计费字符')

    for (const [index, names] of [[0, ['ori_question', 'localization', 'need_content']], [4, ['filter_markdown']]] as const) {
      for (const name of names) {
        expect(guide.tools[index].fields).toContainEqual(expect.objectContaining({ name, required: false }))
        expect(markdown).toContain(`\`${name}\`（可选）`)
      }
    }

    const expected = [
      ['application/json', ['query'], '"count":3'],
      ['application/json', ['url'], '"url":"https://YOUR_PUBLIC_PAGE"'],
      ['multipart/form-data', ['file', 'purpose'], "-F 'purpose=text_recognition'"],
      ['multipart/form-data', ['file'], "-F 'file=@audio.wav'"],
      ['application/json', ['text'], '--output speech.wav']
    ] as const
    for (const [index, [content_type, required, argument]] of expected.entries()) {
      const { tool } = integrationPrices[index]
      const spec = guide.tools[index]
      expect(spec).toMatchObject({ id: `deepseek-tools-${tool}`, method: 'POST', endpoint: `/v1/tools/${tool}`, content_type })
      expect(spec.fields.filter((field: { required: boolean }) => field.required).map((field: { name: string }) => field.name)).toEqual(required)
      expect(spec.example.code).toContain(`curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/${tool}"`)
      expect(spec.example.code).toContain(argument)
      expect(spec.example.code.match(/Authorization: Bearer [^"\n]+/g)).toEqual(['Authorization: Bearer $YOUR_API_KEY'])
      expect(markdown.split(spec.example.code)).toHaveLength(2)
    }
  })

  it('limits the guide and conversation example to the tools in the visible response', () => {
    const response = { description: '', groups: [group({ models: [], tool_pricing: [integrationPrices[1]] })] }
    const { tool_integration: guide } = JSON.parse(buildPlazaJson(response))
    expect(guide.tools).toHaveLength(1)
    expect(guide.tools[0].tool).toBe('fetch')
    const markdown = buildPlazaMarkdown(response)
    expect(markdown).toContain('"type": "web_fetch"')
    expect(markdown).not.toContain('web_search')
    expect(markdown).not.toContain('/v1/tools/ocr')
    expect(markdown).not.toContain('/v1/tools/asr')
    expect(markdown).not.toContain('/v1/tools/tts')
  })

  it('preserves complete source rules in JSON and explains them in Markdown without mutating input', () => {
    const m = model({ time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: true,
      periods: [{ start_time: '09:00', end_time: '12:00', multiplier: 2 }] }, long_context_basis: 'marginal',
      pricing: { ...model().pricing!, reasoning_effort_multipliers: { high: 1.5 } },
      official_pricing: { currency: 'CNY', input_price: 7e-6, output_price: 9e-6, cache_read_price: null,
        cache_write_price: 0, cache_write_1h_price: 14e-6, basis: 'Reference | basis' }
    })
    const response = { description: 'Example <script>unsafe</script>', groups: [group({ name: '=Test|Group', models: [m] }),
      group({ id: 2, name: 'Tools only', models: [], tool_pricing: [{ tool: 'tts' as const, price: 0.9, unit: 'per_10k_chars' as const, currency: 'CNY' as const }] })] }
    const before = JSON.stringify(response)
    const opts = { generatedAt: '2026-01-01T00:00:00Z', sourceUrl: 'https://example.com/api/v1/model-plaza' }
    const json = JSON.parse(buildPlazaJson(response, opts))
    expect(json.scope).toBe('all_visible_groups')
    expect(json.groups).toHaveLength(2)
    expect(json.groups[0].models[0].time_pricing).toEqual(m.time_pricing)
    expect(json.groups[0].models[0].pricing.intervals).toEqual(m.pricing!.intervals)
    expect(json.price_rows.find((r: Record<string, string>) => r.row_kind === 'tool')).toMatchObject({
      tool_price: '0.9', tool_method: 'POST', tool_endpoint: '/v1/tools/tts'
    })
    expect(json.price_rows.find((r: Record<string, string>) => r.row_kind === 'model').tool_endpoint).toBe('')
    expect(json.conventions.currency_conversion_applied).toBe(false)
    const markdown = buildPlazaMarkdown(response, opts)
    expect(markdown).toContain('=Test\\|Group')
    expect(markdown).toContain('Tools only')
    expect(markdown).toContain('deepseek-tools-tts')
    expect(markdown).toContain('`POST /v1/tools/tts`')
    expect(markdown).toContain('工具 ID 用于标识工具，请勿把它填入模型名字段。')
    expect(markdown).toContain('09:00–12:00：×2')
    expect(markdown).toContain('high ×1.5')
    expect(markdown).toContain('仅超出部分按高档计价')
    expect(markdown).not.toContain('<script>')
    expect(JSON.stringify(response)).toBe(before)
    expect(records(buildPlazaCsv(buildPlazaRows(response.groups, 'all'), 'all-groups'))[0].group).toBe("'=Test|Group")
  })
})

describe('actual-cost downloads', () => {
  it('exports each public reference tier at full precision without duplicating holds or repricing it', () => {
    const quotes = [
      { unit: 'second', variant: 'video_with_audio', resolution: '720p', quality: 'high',
        usd: '0.000000123456789012', credit: '0.000000246913578024', estimated: true },
      { unit: 'million_tokens', variant: 'video_input', usd: '7', credit: '14' }
    ]
    const video = {
      id: 'sample/clip', capability: 'video', enabled: true, available: true, verified: true,
      max_cost: '3', estimated_max_credit: 6, units: ['video_token'],
      reference_prices: [
        { ...quotes[0], private_note: 'hidden' }, quotes[1],
        { ...quotes[1], usd: 'hidden' }
      ]
    }
    const response = { description: '', groups: [group({
      models: [], user_rate_multiplier: 2, video_rate_independent: true, video_rate_multiplier: 8,
      model_hub: { models: [video, { ...video, id: 'inactive', enabled: false }] }
    })] }
    const before = JSON.stringify(response)
    const rows = records(buildPlazaCsv(buildPlazaRows(response.groups, 'all'), 'view'))
    expect(rows).toHaveLength(3)
    expect(rows[0]).toMatchObject({ row_kind: 'model_hub', estimated_max_credit: '6', reference_credit: '' })
    expect(rows[1]).toMatchObject({
      row_kind: 'model_hub_reference', model: video.id, capability: 'video', effective_rate: '2',
      unit: 'second', reference_variant: 'video_with_audio', reference_resolution: '720p',
      reference_quality: 'high', reference_estimated: 'true', reference_usd: quotes[0].usd,
      reference_credit: quotes[0].credit, estimated_max_credit: '', per_request_paid: '', input_paid: ''
    })
    expect(rows[2]).toMatchObject({
      row_kind: 'model_hub_reference', unit: 'million_tokens', reference_variant: 'video_input',
      reference_resolution: '', reference_quality: '', reference_estimated: 'false',
      reference_usd: '7', reference_credit: '14', estimated_max_credit: ''
    })
    const doc = JSON.parse(buildPlazaJson(response))
    expect(doc.groups[0].model_hub.models[0].reference_prices).toEqual(quotes)
    expect(doc.price_rows).toEqual(rows)
    const md = buildPlazaMarkdown(response)
    expect(md).toContain('参考单价')
    expect(md).toContain('USD')
    expect(md).toContain('CREDIT')
    expect(md).toContain('每秒')
    expect(md).toContain('每百万 Token')
    expect(md).toContain(`视频（含音频） · 720p · high | 每秒 | ${quotes[0].credit} | ${quotes[0].usd} | 估算`)
    expect(md).toContain('含参考视频 | 每百万 Token | 14 | 7 | 参考')
    expect(md).toContain('24 帧/秒')
    expect(md).toContain('输入和输出时长')
    expect(JSON.stringify([md, doc, rows])).not.toMatch(/hidden|private_note|inactive/)
    expect(JSON.stringify(response)).toBe(before)
  })

  it('keeps missing references blank and an explicit zero credit on its own row', () => {
    const item = {
      id: 'sample/item', capability: 'image', enabled: true, verified: true, available: true,
      max_cost: '1', estimated_max_credit: 0
    }
    const groups = [group({
      models: [], user_rate_multiplier: 0, model_hub: { models: [
        { ...item, id: 'sample/empty', reference_prices: [] },
        { ...item, reference_prices: [{ unit: 'image', usd: '1', credit: '0' }] }
      ] }
    })]
    const rows = records(buildPlazaCsv(buildPlazaRows(groups, 'all'), 'all-groups'))
    expect(rows.filter(r => r.row_kind === 'model_hub_reference')).toMatchObject([
      { model: item.id, reference_usd: '1', reference_credit: '0', effective_rate: '0' }
    ])
    expect(rows.find(r => r.model === 'sample/empty')).toMatchObject({ reference_credit: '', reference_usd: '' })
  })

  it('preserves scopes, does not invent fixed prices and excludes private or stale metadata', () => {
    const video = {
      id: 'same', capability: 'video', enabled: true, available: true, verified: true,
      max_cost: '2', estimated_max_credit: 1, units: ['video_second', 'video_token'],
      pricing: { private: 'hidden' }
    }
    const active = group({
      user_rate_multiplier: 0.5, models: [model({ name: 'legacy' })],
      model_hub: { models: [video, { ...video, id: 'paused', enabled: false }] }
    })
    const second = group({
      id: 2, models: [], model_hub: { models: [
        { ...video, capability: 'embeddings', units: ['token'], estimated_max_credit: 0.00000001 }
      ] }
    })
    const response = { description: '', groups: [active, second] }
    const view = records(buildPlazaCsv(buildPlazaRows(response.groups, 1), 'view'))
    expect(view).toHaveLength(1)
    expect(view[0]).toMatchObject({
      model: 'same', group_id: '1', effective_rate: '0.5', estimated_max_credit: '1',
      billing_mode: 'actual_cost', row_kind: 'model_hub', currency: 'CREDIT',
      capability: 'video', model_endpoint: '/v1/videos', unit: 'video_second|video_token',
      per_request_paid: '', per_request_base: '', input_paid: '', input_base: '', official_unit: ''
    })
    const json = buildPlazaJson(response)
    expect(json).not.toMatch(/hidden|legacy|paused/)
    const doc = JSON.parse(json)
    expect(doc.groups[0].models).toEqual([])
    expect(doc.price_rows).toHaveLength(2)
    expect(doc.price_rows[1].estimated_max_credit).toBe('0.00000001')
    expect(doc.price_rows).toEqual(records(buildPlazaCsv(buildPlazaRows(response.groups, 'all'), 'all-groups')))
    const markdown = buildPlazaMarkdown(response)
    expect(markdown).toContain('实际费用 × 生效倍率')
    expect(markdown).toContain('视频秒数 · 视频 Token')
    expect(markdown).toContain('POST /v1/embeddings')
    expect(markdown).toContain('0.00000001 额度')
    expect(markdown).not.toContain('### 参考单价')
    expect(markdown).not.toMatch(/hidden|legacy|paused|CREDIT\/次/)
  })
})
