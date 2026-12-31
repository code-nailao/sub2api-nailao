/** Price exports use the already-authorized plaza response, never an admin endpoint. */
import { hubPriceUnit, hubPriceVariant, hubReferencePrices } from '../../../../../extensions/sources-ui/model-plaza/hubPrices'
import { hubEndpoint } from '../../../../../extensions/sources-ui/model-plaza/hubTypes'
import { translatePlazaTable } from '../../../../../extensions/sources-ui/model-plaza/tableMessages'
import { resolveIntervalPrices } from '@/utils/pricing'
import type {
  ModelPlazaGroup, ModelPlazaResponse, PlazaModel, PlazaOfficialPricing, PlazaTool, PriceCurrency, UserPricingInterval
} from '../../../../../extensions/sources-ui/model-plaza/types'
import { buildPlazaToolRows, plazaToolCurl, plazaToolRequest, type PlazaToolRow } from '../../../../../extensions/sources-ui/model-plaza/plazaTools'
import {
  billingMode, buildPlazaRows, currencySymbol, effectiveRate, formatHubCredit, formatHubUnits, offeringRate, publishedHubModels,
  officialCurrency, officialIntervals, pricingCurrency, resolveOfficialInterval, sortByContext, tierLabel,
  type PlazaOffering, type PlazaRow
} from './plazaDisplay'

const PER_MILLION = 1_000_000

// Keep the original columns in place; integrations may still read them by position.
const HEADER = [
  'platform', 'model', 'group', 'group_rate', 'effective_rate', 'billing_mode', 'context_tier',
  'input_paid', 'output_paid', 'cache_write_paid', 'cache_write_1h_paid', 'cache_write_12h_paid',
  'cache_read_paid', 'input_official', 'output_official', 'cache_write_official', 'cache_read_official', 'unit',
  'row_kind', 'currency', 'official_currency', 'official_unit', 'group_id',
  'input_base', 'output_base', 'cache_write_base', 'cache_write_1h_base', 'cache_write_12h_base', 'cache_read_base',
  'image_input_base', 'image_output_base', 'image_input_paid', 'image_output_paid',
  'cache_write_1h_official', 'cache_write_12h_official', 'image_input_official', 'image_output_official',
  'per_request_base', 'per_request_paid', 'tool_price', 'min_tokens', 'max_tokens',
  'long_context_basis', 'long_context_pricing_enabled', 'time_pricing',
  'peak_rate_enabled', 'peak_start', 'peak_end', 'peak_rate_multiplier',
  'image_rate_independent', 'image_rate_multiplier', 'video_rate_independent', 'video_rate_multiplier',
  'reasoning_effort_multipliers', 'official_source_url', 'official_basis', 'official_verified_at', 'price_basis',
  'tool_method', 'tool_endpoint', 'tool_base_price', 'capability', 'model_endpoint', 'estimated_max_credit',
  'reference_variant', 'reference_resolution', 'reference_quality', 'reference_usd', 'reference_credit', 'reference_estimated'
] as const

type Column = typeof HEADER[number]
type ExportRow = Record<Column, string>
type PriceKey = 'input_price' | 'output_price' | 'cache_write_price' | 'cache_write_1h_price' |
  'cache_write_12h_price' | 'cache_read_price' | 'image_input_price' | 'image_output_price'
type Prices = Partial<Record<PriceKey, number | null>>
const PRICE_KEYS: PriceKey[] = [
  'input_price', 'output_price', 'cache_write_price', 'cache_write_1h_price', 'cache_write_12h_price',
  'cache_read_price', 'image_input_price', 'image_output_price'
]

/** Format real zero as zero; keep missing prices empty and remove floating-point display noise. */
function num(value: number | null | undefined, scale = 1): string {
  if (value == null || !Number.isFinite(value)) return ''
  return String(Number((value * scale).toPrecision(12)))
}

function emptyRow(): ExportRow {
  return Object.fromEntries(HEADER.map(key => [key, ''])) as ExportRow
}

function tokenUnit(currency: string): string { return `${currency.toLowerCase()}_per_1m_tokens` }
function requestUnit(currency: string, mode: string): string {
  return `${currency.toLowerCase()}_${mode === 'image' ? 'per_image' : mode === 'video' ? 'per_video' : 'per_request'}`
}
function priceColumn(key: PriceKey, kind: 'base' | 'paid' | 'official'): Column {
  return `${key.replace(/_price$/, '')}_${kind}` as Column
}
function fillPrices(row: ExportRow, source: Prices | null | undefined, kind: 'base' | 'paid' | 'official', multiplier = 1) {
  for (const key of PRICE_KEYS) row[priceColumn(key, kind)] = num(source?.[key], PER_MILLION * multiplier)
}

function modelRow(offering: PlazaOffering): ExportRow {
  const { model, group } = offering
  const row = emptyRow()
  Object.assign(row, {
    platform: model.platform, model: model.name, group: group.name, group_id: String(group.id),
    group_rate: num(group.rate_multiplier), effective_rate: num(offeringRate(offering)),
    billing_mode: billingMode(model), row_kind: 'model', currency: pricingCurrency(model),
    official_currency: model.official_pricing ? officialCurrency(model.official_pricing) : '',
    official_unit: model.official_pricing ? tokenUnit(officialCurrency(model.official_pricing)) : '',
    long_context_basis: model.long_context_basis ?? '',
    long_context_pricing_enabled: String(group.long_context_pricing_enabled),
    time_pricing: model.time_pricing ? JSON.stringify(model.time_pricing) : '',
    peak_rate_enabled: String(group.peak_rate_enabled), peak_start: group.peak_start, peak_end: group.peak_end,
    peak_rate_multiplier: num(group.peak_rate_multiplier),
    image_rate_independent: String(group.image_rate_independent), image_rate_multiplier: num(group.image_rate_multiplier),
    video_rate_independent: String(group.video_rate_independent), video_rate_multiplier: num(group.video_rate_multiplier),
    reasoning_effort_multipliers: model.pricing?.reasoning_effort_multipliers ? JSON.stringify(model.pricing.reasoning_effort_multipliers) : '',
    official_source_url: model.official_pricing?.source_url ?? '', official_basis: model.official_pricing?.basis ?? '',
    official_verified_at: model.official_pricing?.verified_at ?? '',
    price_basis: 'standard_period; apply conditional time/peak/reasoning multipliers when applicable'
  })
  return row
}

/** Interval image prices follow the same explicit-zero / null-fallback rule. */
function resolveExportInterval(interval: UserPricingInterval, base: Prices | null): UserPricingInterval & Prices {
  const image = interval as UserPricingInterval & Prices
  return {
    ...base,
    ...resolveIntervalPrices(interval, { input_price: null, output_price: null, cache_write_price: null, cache_read_price: null, ...base }),
    image_input_price: image.image_input_price ?? base?.image_input_price ?? null,
    image_output_price: image.image_output_price ?? base?.image_output_price ?? null
  }
}

function resolvedOfficial(model: PlazaModel, interval: UserPricingInterval | null): Prices | null {
  const official = model.official_pricing
  if (!official) return null
  const intervals = officialIntervals(model)
  if (!intervals.length) return official
  if (!interval) return null
  const matching = intervals.find(iv => iv.min_tokens === interval.min_tokens && iv.max_tokens === interval.max_tokens)
  return matching ? resolveOfficialInterval(matching, official) : null
}

function tokenRow(offering: PlazaOffering, interval: UserPricingInterval | null): ExportRow {
  const row = modelRow(offering)
  const model = offering.model
  const base: Prices | null = interval ? resolveExportInterval(interval, model.pricing) : model.pricing
  row.unit = tokenUnit(row.currency)
  row.context_tier = interval ? tierLabel(interval) : ''
  row.min_tokens = interval ? num(interval.min_tokens) : ''
  row.max_tokens = interval ? num(interval.max_tokens) : ''
  fillPrices(row, base, 'base')
  fillPrices(row, base, 'paid', offeringRate(offering))
  fillPrices(row, resolvedOfficial(model, interval), 'official')
  return row
}

function requestRow(offering: PlazaOffering, interval: UserPricingInterval | null): ExportRow {
  const row = modelRow(offering)
  const model = offering.model
  // A token input price must never be relabeled as a per-request price.
  const value = interval?.per_request_price ?? model.pricing?.per_request_price
  row.unit = requestUnit(row.currency, billingMode(model))
  row.context_tier = interval?.tier_label ?? ''
  row.min_tokens = interval ? num(interval.min_tokens) : ''
  row.max_tokens = interval ? num(interval.max_tokens) : ''
  row.per_request_base = num(value)
  row.per_request_paid = num(value == null ? null : value * offeringRate(offering))
  row.input_paid = row.per_request_paid // original CSV column, unit is explicit
  // Official model references are per-token even when the channel charges per request.
  if (!officialIntervals(model).length) fillPrices(row, model.official_pricing, 'official')
  return row
}

function unmatchedOfficialRows(offering: PlazaOffering, matched: UserPricingInterval[]): ExportRow[] {
  const official = offering.model.official_pricing
  if (!official) return []
  return officialIntervals(offering.model)
    .filter(iv => !matched.some(m => m.min_tokens === iv.min_tokens && m.max_tokens === iv.max_tokens))
    .map(iv => {
      const row = modelRow(offering)
      row.row_kind = 'official_reference'
      row.currency = officialCurrency(official)
      row.unit = tokenUnit(row.currency)
      row.effective_rate = ''
      row.context_tier = tierLabel(iv)
      row.min_tokens = num(iv.min_tokens)
      row.max_tokens = num(iv.max_tokens)
      row.price_basis = 'official_reference_only; not a customer charge'
      fillPrices(row, resolveOfficialInterval(iv, official), 'official')
      return row
    })
}

function offeringRows(offering: PlazaOffering): ExportRow[] {
  const { hub, group } = offering
  if (hub) {
    const base = {
      ...emptyRow(),
      platform: group.platform, model: hub.id, group: group.name, group_id: String(group.id),
      group_rate: num(group.rate_multiplier), effective_rate: num(offering.rate),
      billing_mode: 'actual_cost', currency: 'CREDIT',
      capability: hub.capability, model_endpoint: hubEndpoint(hub.capability) ?? ''
    }
    // Keep a single reservation row per offer. Reference tiers are already scaled by the server.
    return [{
      ...base, row_kind: 'model_hub',
      unit: hub.units?.join('|') ?? '', estimated_max_credit: formatHubCredit(hub.estimated_max_credit),
      price_basis: 'actual cost × effective_rate. estimated_max_credit already includes this rate'
    }, ...hubReferencePrices(hub).map(price => ({
      ...base, row_kind: 'model_hub_reference', unit: price.unit,
      reference_variant: price.variant ?? '', reference_resolution: price.resolution ?? '',
      reference_quality: price.quality ?? '', reference_usd: price.usd, reference_credit: price.credit,
      reference_estimated: String(price.estimated === true),
      price_basis: 'Reference unit prices only. reference_credit already includes effective_rate.'
    }))]
  }
  const model = offering.model
  const p = model.pricing
  const intervals = sortByContext(p?.intervals ?? [])
  if (billingMode(model) !== 'token') {
    const rows = intervals.length ? intervals.map(iv => requestRow(offering, iv)) : [requestRow(offering, null)]
    return [...rows, ...unmatchedOfficialRows(offering, [])]
  }
  const resolved = p ? intervals.map(iv => resolveExportInterval(iv, p)) : []
  return [
    ...(resolved.length ? resolved.map(iv => tokenRow(offering, iv)) : [tokenRow(offering, null)]),
    ...unmatchedOfficialRows(offering, resolved)
  ]
}

function toolRow({ group, pricing }: PlazaToolRow): ExportRow {
  const row = emptyRow()
  const { method, endpoint } = plazaToolRequest(pricing.tool)
  Object.assign(row, {
    platform: group.platform, model: `deepseek-tools-${pricing.tool}`, group: group.name, group_id: String(group.id),
    group_rate: num(group.rate_multiplier), effective_rate: num(pricing.rate_multiplier ?? 1), billing_mode: 'tool', row_kind: 'tool',
    currency: pricing.currency, unit: `${pricing.currency.toLowerCase()}_${pricing.unit}`, tool_price: num(pricing.price),
    tool_base_price: num(pricing.base_price),
    price_basis: pricing.base_price != null ? 'tool_base_price × effective_rate; tool_price is final' : 'tool_price is final',
    tool_method: method, tool_endpoint: endpoint
  })
  return row
}

function exportRows(rows: PlazaRow[], mode: 'view' | 'all-groups', tools: PlazaToolRow[] = []): ExportRow[] {
  return [
    ...rows.flatMap(row => (mode === 'all-groups' ? row.offerings : [row.primary]).flatMap(offeringRows)),
    ...tools.map(toolRow)
  ]
}

function escapeCell(value: string): string {
  // Prevent spreadsheet formula evaluation for user-editable group names/descriptions.
  const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value
  return /[",\n\r]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe
}

/** CSV values are per-million tokens, per explicit request tier, or the tool's own unit. */
export function buildPlazaCsv(rows: PlazaRow[], mode: 'view' | 'all-groups', tools: PlazaToolRow[] = []): string {
  const lines = [[...HEADER], ...exportRows(rows, mode, tools).map(row => HEADER.map(key => row[key]))]
  return '\uFEFF' + lines.map(cells => cells.map(escapeCell).join(',')).join('\r\n')
}

const TOOL_INPUTS: Record<PlazaTool, {
  content_type: 'application/json' | 'multipart/form-data'
  fields: { name: string; required: boolean; constraints: string }[]
}> = {
  search: { content_type: 'application/json', fields: [
    { name: 'query', required: true, constraints: '1–128 字符，不可为空白' },
    { name: 'count', required: false, constraints: '整数 1–50，默认 10' },
    { name: 'ori_question', required: false, constraints: '原始问题，1–128 字符；null 视为省略' },
    { name: 'localization', required: false, constraints: '用于本地化结果的 IPv4 或 IPv6 地址；空字符串表示不指定' },
    { name: 'need_content', required: false, constraints: '布尔值，是否在结果中包含网页正文，默认 false' }
  ] },
  fetch: { content_type: 'application/json', fields: [
    { name: 'url', required: true, constraints: '不带凭据的公网 HTTP/HTTPS URL，最多 8192 字节' }
  ] },
  ocr: { content_type: 'multipart/form-data', fields: [
    { name: 'file', required: true, constraints: 'PDF、Word、PowerPoint 或图片，文件最大 100 MiB' },
    { name: 'purpose', required: true, constraints: '固定为 text_recognition' }
  ] },
  asr: { content_type: 'multipart/form-data', fields: [
    { name: 'file', required: true, constraints: '16 位 PCM WAV 或 Ogg Opus，最长 120 秒，文件最大 8 MiB' }
  ] },
  tts: { content_type: 'application/json', fields: [
    { name: 'text', required: true, constraints: '不可为空白，最多 10000 个计费字符；汉字计 2，其他字符计 1' },
    { name: 'format', required: false, constraints: 'wav 或 pcm；成功时返回音频' },
    { name: 'voice_id', required: false, constraints: '非空白字符串，最多 128 字节' },
    { name: 'filter_markdown', required: false, constraints: '布尔值，是否在朗读前去掉 Markdown 格式，默认 true' }
  ] }
}

function toolIntegration(rows: PlazaToolRow[]) {
  return {
    authorization: 'Bearer $YOUR_API_KEY',
    base_url: '$YOUR_MAIN_ORIGIN',
    tools: [...new Set(rows.map(({ pricing }) => pricing.tool))].map(tool => ({
      tool,
      id: `deepseek-tools-${tool}`,
      ...plazaToolRequest(tool),
      ...TOOL_INPUTS[tool],
      example: { language: 'sh', code: plazaToolCurl(tool) }
    }))
  }
}

function toolIntegrationMarkdown(integration: ReturnType<typeof toolIntegration>): string[] {
  if (integration.tools.length === 0) return []
  const webTypes = integration.tools.flatMap(({ tool }) =>
    tool === 'search' ? ['web_search'] : tool === 'fetch' ? ['web_fetch'] : [])
  const lines = [
    '## DeepSeek 工具接入', '',
    `### ${translatePlazaTable('modelPlaza.tools.apiTitle')}`, '',
    translatePlazaTable('modelPlaza.tools.apiHint'), '',
    `### ${translatePlazaTable('modelPlaza.tools.billingTitle')}`, '',
    translatePlazaTable('modelPlaza.tools.rateHint'), '',
    '### 接口参数与示例', '',
    translatePlazaTable('modelPlaza.tools.idHint'), '',
    '独立工具接口使用 `Authorization: Bearer $YOUR_API_KEY`。`YOUR_MAIN_ORIGIN` 是不带 `/v1` 的站点地址，`YOUR_API_KEY` 是提供该工具的分组 Key；请将它们设为本地环境变量。', '',
    '对话请求应选择该 Key 可用的真实模型。Key 上的「DeepSeek 工具注入」开关只控制对话是否自动添加联网工具；关闭后仍可显式声明分组已启用的联网工具，也不影响独立接口。', ''
  ]
  if (webTypes.length) {
    const chatExample = {
      model: 'YOUR_DEEPSEEK_MODEL_ID',
      messages: [{ role: 'user', content: webTypes.includes('web_search') ? '查找 Vue 的官方文档' : '读取 https://YOUR_PUBLIC_PAGE 的内容' }],
      tools: [{ type: webTypes[0] }]
    }
    lines.push(
      `对话联网可在请求的 \`tools\` 中声明本次报价所列类型：${webTypes.map(type => `\`${type}\``).join('、')}。以下是 \`POST /v1/chat/completions\` 的 JSON 请求体，请替换其中的模型 ID：`, '',
      '```json', JSON.stringify(chatExample, null, 2), '```', ''
    )
  }
  if (integration.tools.some(({ tool }) => tool === 'fetch')) {
    lines.push('抓取示例中的 `YOUR_PUBLIC_PAGE` 请换成目标公网地址，保留 `https://` 或改用 `http://`。', '')
  }
  if (integration.tools.some(({ content_type }) => content_type === 'multipart/form-data')) {
    lines.push('上传示例中的文件名请换成本地路径；`curl -F` 会自动设置 multipart 类型与边界。', '')
  }
  for (const { id, method, endpoint, content_type, fields, example } of integration.tools) {
    lines.push(`### ${id}`, '', `\`${method} ${endpoint}\` · \`${content_type}\``, '')
    for (const { name, required, constraints } of fields) {
      lines.push(`- \`${name}\`（${required ? '必填' : '可选'}）：${constraints}。`)
    }
    lines.push('', '```sh', example.code, '```', '')
  }
  return lines
}

export interface PlazaExportOptions { generatedAt?: string; sourceUrl?: string }

/** Source prices stay per-token; price_rows are normalized for spreadsheet/downstream use. */
export function buildPlazaPriceDocument(response: ModelPlazaResponse, options: PlazaExportOptions = {}) {
  const groups: ModelPlazaGroup[] = response.groups.map(group => group.model_hub ? {
    ...group,
    models: [],
    tool_pricing: undefined,
    model_hub: {
      icon: group.model_hub.icon,
      models: publishedHubModels(group).map(hub => {
        const { id, name, capability, enabled, verified, available, max_cost, estimated_max_credit, units } = hub
        const prices = hubReferencePrices(hub)
        return {
          id, name, capability, enabled, verified, available, max_cost, estimated_max_credit, units,
          ...(prices.length ? { reference_prices: prices } : {})
        }
      })
    }
  } : {
    ...group,
    models: group.models.map(model => ({
      ...model,
      pricing_currency: pricingCurrency(model),
      official_pricing: model.official_pricing ? { ...model.official_pricing, currency: officialCurrency(model.official_pricing) } : null
    }))
  })
  const tools = buildPlazaToolRows(groups)
  return {
    schema_version: 1,
    generated_at: options.generatedAt ?? new Date().toISOString(),
    source_url: options.sourceUrl ?? '',
    scope: 'all_visible_groups',
    conventions: {
      source_token_price_unit: 'per_token',
      normalized_token_price_unit: 'per_1m_tokens',
      currency_conversion_applied: false,
      credit_unit: 'CREDIT is the site balance unit ($), not USD. No currency conversion is performed; recharge conversion follows the site rules.',
      customer_price_basis: 'standard_period; base price multiplied once by the effective group/personal or independent media rate',
      ...(groups.some(group => group.model_hub) ? {
        model_hub: 'Actual cost × effective_rate, without extra media or peak rates. estimated_max_credit is the maximum reservation per request, including the rate.',
        model_hub_reference: 'Each reference row lists USD and CREDIT per unit. CREDIT includes effective_rate. Estimated rows are approximations. Only the final usage receipt determines the charge.'
      } : {}),
      conditional_pricing: 'Apply time_pricing, peak and reasoning rules only when their conditions match; this is not a live-time quote.',
      official_price_basis: 'Independent reference only; never a replacement for channel base prices or customer charges.',
      missing_price: 'null in source; empty string in price_rows; zero is an explicit price',
      service_tiers: 'Fast/Flex/Ultra Fast prices are not supplied by this public response. Do not infer 1x or free pricing; obtain the service-tier policy separately.',
      fixed_tools: 'tool_price includes the applicable multiplier. Charges depend on actual usage. Direct calls incur only tool charges. When you use a tool in a model conversation, model charges also apply.',
      tool_requests: 'Use the corresponding group’s API key with tool_method and tool_endpoint. For row_kind=tool, the model column contains a tool ID. Do not enter it in the model name field.',
      source_of_truth: 'groups preserve the complete authorized public response; price_rows are a normalized convenience view'
    },
    description: response.description,
    cn_note: response.cn_note ?? '',
    groups,
    price_rows: exportRows(buildPlazaRows(groups, 'all'), 'all-groups', tools),
    ...(tools.length ? { tool_integration: toolIntegration(tools) } : {})
  }
}

export function buildPlazaJson(response: ModelPlazaResponse, options: PlazaExportOptions = {}): string {
  return JSON.stringify(buildPlazaPriceDocument(response, options), null, 2) + '\n'
}

function md(value: string): string {
  return value.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    .replace(/\\/g, '\\\\').replace(/[|`*_\[\]]/g, '\\$&').replace(/\r?\n/g, '<br>')
}
function money(value: number | null | undefined, currency: PriceCurrency, scale = PER_MILLION): string {
  const n = num(value, scale)
  return n === '' ? '—' : `${currencySymbol(currency)}${n}`
}
function priceCells(p: Prices | null | undefined, currency: PriceCurrency, multiplier = 1): string[] {
  return PRICE_KEYS.map(key => money(p?.[key], currency, PER_MILLION * multiplier))
}
function priceTable(title: string, prices: Prices | null, intervals: UserPricingInterval[], currency: PriceCurrency, multiplier = 1, official?: PlazaOfficialPricing): string[] {
  const head = ['档位', '输入', '输出', '缓存写入', '写入 1h', '写入 12h', '缓存读取', '图片输入', '图片输出']
  const entries = intervals.length ? intervals.map(iv => ({
    label: tierLabel(iv), prices: official ? resolveOfficialInterval(iv, official) : resolveExportInterval(iv, prices)
  })) : [{ label: '基础档', prices }]
  return [
    `**${title}（${currency} / 百万 Token）**`, '',
    `| ${head.join(' | ')} |`, `| ${head.map(() => '---').join(' | ')} |`,
    ...entries.map(entry => `| ${[md(entry.label), ...priceCells(entry.prices, currency, multiplier)].join(' | ')} |`), ''
  ]
}

/** Readable complete guide. Raw JSON alongside it preserves rules without lossy prose conversion. */
export function buildPlazaMarkdown(response: ModelPlazaResponse, options: PlazaExportOptions = {}): string {
  const generatedAt = options.generatedAt ?? new Date().toISOString()
  const lines = [
    '# 模型价目与下游配置说明', '', `生成时间：${md(generatedAt)}`, '',
    '范围：当前账号可见的全部分组、模型和工具。页面的推荐、搜索、分组筛选不缩减本文件。', '',
    '- 渠道基础价 × 生效倍率 = 标准时段实付价；专属倍率优先，图片和视频可使用各自独立倍率。',
    '- CREDIT 为站内余额单位（$），不表示美元，不做汇率换算，充值折算依站点规则。未注明币种时按 CREDIT 处理。',
    '- 官方参考价独立列示，不是渠道基础价，也不参与客户扣费。CNY 为人民币、USD 为美元；明确标注的币种原样保留。',
    '- Token 表格单位为百万 Token。按次、图片、视频与工具使用各自单位，不能混用。',
    '- 以下实付价为标准时段、未触发额外条件的价格。存在分时、高峰或推理倍率时，按对应条件叠加，不要重复乘分组倍率。',
    '- “—”表示没有提供价格，0 表示明确零价。未提供的价格或服务档位请勿猜为免费。',
    '- Fast / Flex / Ultra Fast 的价格或倍率未由此公开响应提供，不能据此认定为 1 倍或免费；使用这些档位前需另行确认。',
    '- 完整 JSON 的 groups 保留本次公开响应提供的原始每 Token 价格和规则；price_rows 为每百万 Token 等单位的整理视图。', ''
  ]
  if (options.sourceUrl) lines.push(`数据接口：${md(options.sourceUrl)}`, '')
  if (response.description.trim()) lines.push('## 站点价格说明', '', md(response.description), '')
  if (response.cn_note?.trim()) lines.push(`国模说明：${md(response.cn_note)}`, '')
  lines.push(...toolIntegrationMarkdown(toolIntegration(buildPlazaToolRows(response.groups))))

  for (const group of response.groups) {
    lines.push(`## ${md(group.name)}`, '', `平台：${md(group.platform)}；分组 ID：${group.id}；分组倍率：${num(group.rate_multiplier)}；当前生效倍率：${num(effectiveRate(group))}。`, '')
    if (group.description) lines.push(md(group.description), '')
    if (group.model_hub) {
      const models = publishedHubModels(group)
      lines.push(translatePlazaTable('modelPlaza.hub.hint'), '')
      const references = models.flatMap(hub => hubReferencePrices(hub).map(price => ({ id: hub.id, price })))
      if (references.length) {
        lines.push('### 参考单价', '')
        if (references.some(({ price }) => price.estimated && price.unit === 'second')) {
          lines.push(translatePlazaTable('modelPlaza.hub.videoEstimate'), '')
        }
        if (references.some(({ price }) => price.variant === 'video_input')) {
          lines.push(translatePlazaTable('modelPlaza.hub.videoInput'), '')
        }
        lines.push('| 模型 ID | 规格 | 单位 | 站内额度（CREDIT） | 美元（USD） | 口径 |', '| --- | --- | --- | --- | --- | --- |')
        for (const { id, price } of references) {
          const variant = hubPriceVariant(price, translatePlazaTable)
          const spec = [variant, price.resolution, price.quality].filter(Boolean).join(' · ') || '—'
          const unit = hubPriceUnit(price, translatePlazaTable)
          const basis = price.estimated ? '估算' : '参考'
          lines.push(`| ${md(id)} | ${md(spec)} | ${md(unit)} | ${price.credit} | ${price.usd} | ${basis} |`)
        }
        lines.push('')
      }
      lines.push('### 接口与预留', '',
        '| 模型 ID | 能力 | 接口 | 计量依据 | 单次最高预留 |', '| --- | --- | --- | --- | --- |')
      for (const hub of models) {
        const capability = translatePlazaTable(`modelPlaza.hub.capabilities.${hub.capability}`)
        const usage = formatHubUnits(hub.units, translatePlazaTable)
        lines.push(`| ${md(hub.id)} | ${capability} | \`POST ${hubEndpoint(hub.capability)}\` | ${md(usage)} | ${formatHubCredit(hub.estimated_max_credit)} 额度 |`)
      }
      lines.push('')
      continue
    }
    if (group.image_rate_independent) lines.push(`图片独立倍率：${num(group.image_rate_multiplier)}。`, '')
    if (group.video_rate_independent) lines.push(`视频独立倍率：${num(group.video_rate_multiplier)}。`, '')
    if (group.peak_rate_enabled) lines.push(`高峰规则：${md(group.peak_start)}–${md(group.peak_end)}，叠加 ×${num(group.peak_rate_multiplier)}（站点时区，以接口配置为准）。`, '')
    if (group.upstream_rejection_billing_enabled) lines.push(`上游明确拒绝固定费用：${num(group.upstream_rejection_price)} 余额单位；独立于正常 Token 费用。`, '')

    for (const model of group.models) {
      const currency = pricingCurrency(model)
      const offering: PlazaOffering = { group, model, rate: effectiveRate(group), personal: group.user_rate_multiplier != null }
      const rate = offeringRate(offering)
      const p = model.pricing
      lines.push(`### ${md(model.name)}`, '', `计费：${billingMode(model)}；币种：${currency}；本模型生效倍率：${num(rate)}。`, '')
      if (billingMode(model) === 'token') {
        lines.push(...priceTable('渠道基础价', p, p?.intervals ?? [], currency))
        lines.push(...priceTable('标准时段实付价', p, p?.intervals ?? [], currency, rate))
        if ((p?.intervals.length ?? 0) > 0) lines.push(`上下文计价：${model.long_context_basis === 'marginal' ? '仅超出部分按高档计价' : '按所在档位对整单计价'}；区间边界以 JSON 的 min_tokens / max_tokens 为准。`, '')
      } else {
        const entries = p?.intervals.length ? p.intervals : [null]
        const unit = billingMode(model) === 'image' ? '张' : billingMode(model) === 'video' ? '个视频' : '次'
        lines.push(`| 档位 | 基础价（${currency}/${unit}） | 标准时段实付价 |`, '| --- | --- | --- |')
        for (const iv of entries) {
          const value = iv?.per_request_price ?? p?.per_request_price
          lines.push(`| ${md(iv?.tier_label ?? '基础档')} | ${money(value, currency, 1)} | ${money(value, currency, rate)} |`)
        }
        lines.push('')
      }
      if (model.time_pricing?.periods.length) {
        lines.push(`分时规则（${md(model.time_pricing.timezone)}，${model.time_pricing.weekdays_only ? '仅工作日' : '每天'}）：`, '')
        for (const period of model.time_pricing.periods) lines.push(`- ${md(period.start_time)}–${md(period.end_time)}：×${num(period.multiplier)}`)
        lines.push('')
      }
      if (p?.reasoning_effort_multipliers && Object.keys(p.reasoning_effort_multipliers).length) {
        lines.push(`推理等级倍率：${Object.entries(p.reasoning_effort_multipliers).map(([level, value]) => `${md(level)} ×${num(value)}`).join('；')}。`, '')
      }
      const official = model.official_pricing
      if (official) {
        lines.push(...priceTable('官方参考价（独立参考，不用于扣费）', official, official.intervals ?? [], officialCurrency(official), 1, official))
        if (official.source_url) lines.push(`参考来源：${md(official.source_url)}`, '')
        if (official.basis) lines.push(`参考口径：${md(official.basis)}`, '')
        if (official.verified_at) lines.push(`核验日期：${md(official.verified_at)}`, '')
      } else lines.push('官方参考价：未提供。', '')
    }
    const tools = buildPlazaToolRows([group])
    if (tools.length) {
      lines.push('### 工具价格', '', '| 工具 ID | 1× 基准价 | 倍率 | 实付价 | 单位 | 工具接口 |', '| --- | --- | --- | --- | --- | --- |')
      for (const { pricing } of tools) {
        const { method, endpoint } = plazaToolRequest(pricing.tool)
        lines.push(`| deepseek-tools-${pricing.tool} | ${pricing.base_price == null ? '—' : money(pricing.base_price, pricing.currency, 1)} | ${pricing.rate_multiplier == null ? '—' : num(pricing.rate_multiplier) + '×'} | ${money(pricing.price, pricing.currency, 1)} | ${pricing.unit} | \`${method} ${endpoint}\` |`)
      }
      lines.push('', 'OCR 按成功识别页数；ASR 时长向上取整到秒；TTS 每个汉字计 2 个字符，其他字符（含空格）计 1 个。', '')
    }
  }
  return lines.join('\n')
}

export function downloadText(filename: string, content: string, mime = 'text/plain;charset=utf-8') {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}

export function downloadCsv(filename: string, content: string) {
  downloadText(filename, content, 'text/csv;charset=utf-8')
}

export function plazaApiUrl(): string {
  return `${window.location.origin}/api/v1/model-plaza`
}
