export type PlazaTranslate = (key: string, values?: Record<string, string | number>) => string

/** Default copy matches Main's Chinese model-plaza messages; Main supplies its own translator. */
export const tableMessages: Record<string, string> = {
  'modelPlaza.section.models': '{count} 个模型',
  'modelPlaza.table.model': '模型',
  'modelPlaza.table.copyModelId': '复制模型 ID {model}',
  'modelPlaza.table.input': '输入',
  'modelPlaza.table.output': '输出',
  'modelPlaza.table.cache': '缓存',
  'modelPlaza.table.cacheWrite': '写入',
  'modelPlaza.table.cacheRead': '读取',
  'modelPlaza.table.cacheWriteShort': '写',
  'modelPlaza.table.cacheReadShort': '读',
  'modelPlaza.table.tierHint': '按单次请求的总上下文（输入 + 缓存写入 + 缓存读取）所在档位对整单计价',
  'modelPlaza.table.tierHintMarginal': '仅超过阈值的部分按该档计价，输出不加价',
  'modelPlaza.table.reasoningMultiplierBadge': '{effort} ×{multiplier}',
  'modelPlaza.table.reasoningMultiplierHint': '最终转发的思考等级为 {effort} 时，整次请求的计费与额度消耗乘以 {multiplier}；未配置的等级按 1 倍计费',
  'modelPlaza.table.marginalBadge': '超出部分计价',
  'modelPlaza.table.timePricingRowHint': '按 {timezone} 时间，在该时段内发起的请求按本行价格计费',
  'modelPlaza.table.timePricingRowHintWeekdays': '按 {timezone} 时间，仅工作日（周一至周五）在该时段内发起的请求按本行价格计费，周末全天按标准价',
  'modelPlaza.table.timePricingRowHintPeak': '；本行价格未含高峰倍率，与高峰时段 {window} 重叠的部分实付再乘 ×{multiplier}',
  'modelPlaza.table.timePricingWeekdays': '工作日',
  'modelPlaza.table.timePricingRateHint': '生效倍率 {rate} × 时段倍率 {multiplier}',
  'modelPlaza.table.paidPrice': '实付价格',
  'modelPlaza.table.officialPrice': '官方价格',
  'modelPlaza.table.officialShort': '官方',
  'modelPlaza.table.rate': '倍率',
  'modelPlaza.table.lowest': '最低',
  'modelPlaza.table.groups': '可用分组',
  'modelPlaza.table.groupCount': '{count} 个分组',
  'modelPlaza.table.jumpToGroup': '切到「{group}」的实付价',
  'modelPlaza.table.rateFormula': '单价 {base} × {rate} = 实付 {paid}',
  'modelPlaza.table.cacheWrite1hShort': '1h',
  'modelPlaza.table.cacheWrite12hShort': '12h',
  'modelPlaza.table.unitPerMillion': '$ / 1M token',
  'modelPlaza.table.perUnitRequest': '/ 次',
  'modelPlaza.table.perUnitImage': '/ 张',
  'modelPlaza.table.perRequest': '按次计费',
  'modelPlaza.table.perImage': '按图片计费',
}

export const translatePlazaTable: PlazaTranslate = (key, values) =>
  (tableMessages[key] ?? key).replace(/\{(\w+)\}/g, (placeholder, name: string) =>
    values?.[name] == null ? placeholder : String(values[name]),
  )
