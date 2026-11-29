/**
 * 首页价格区的展示换算：把公开模型广场接口 `/api/v1/model-plaza` 的返回
 * 整理成「平台 → 分组 → 模型行」，按分组倍率换算实付价、格式化数字、做搜索与标签过滤。
 *
 * 纯函数、无 Vue、无网络、不复制计费逻辑——只做展示换算。数字口径与站内模型广场一致：
 * token 实付单价 = 目录单价 × 分组生效倍率 × 1,000,000（每百万 token）；
 * 按次 / 按张 / 按条则 = 目录单价 × 倍率（不换算为百万）。
 */

export const PER_MILLION = 1_000_000;
export const BILLING_TOKEN = "token";
export const BILLING_PER_REQUEST = "per_request";
export const BILLING_IMAGE = "image";
export const BILLING_VIDEO = "video";

export interface PlazaInterval {
  min_tokens: number;
  max_tokens: number | null;
  tier_label?: string;
  input_price: number | null;
  output_price: number | null;
  cache_write_price: number | null;
  cache_write_1h_price?: number | null;
  cache_write_12h_price?: number | null;
  cache_read_price: number | null;
  input_multiplier?: number | null;
  output_multiplier?: number | null;
  cache_write_multiplier?: number | null;
  cache_read_multiplier?: number | null;
  per_request_price: number | null;
}
export interface PlazaPricing {
  billing_mode: string;
  input_price: number | null;
  output_price: number | null;
  cache_write_price: number | null;
  cache_write_1h_price?: number | null;
  cache_write_12h_price?: number | null;
  cache_read_price: number | null;
  image_input_price: number | null;
  image_output_price: number | null;
  per_request_price: number | null;
  intervals: PlazaInterval[];
}
export interface PlazaOfficial {
  input_price: number | null;
  output_price: number | null;
  cache_write_price: number | null;
  cache_read_price: number | null;
  intervals?: PlazaInterval[];
}
export interface PlazaTimePeriod {
  start_time: string;
  end_time: string;
  multiplier: number;
}
export interface PlazaModel {
  name: string;
  platform: string;
  pricing: PlazaPricing | null;
  official_pricing: PlazaOfficial | null;
  long_context_basis?: "whole_request" | "marginal";
  time_pricing?: {
    timezone: string;
    weekdays_only?: boolean;
    periods: PlazaTimePeriod[];
  };
}
export interface PlazaGroup {
  id: number;
  name: string;
  description: string;
  platform: string;
  subscription_type: string;
  rate_multiplier: number;
  image_rate_independent: boolean;
  image_rate_multiplier: number;
  video_rate_independent: boolean;
  video_rate_multiplier: number;
  long_context_pricing_enabled: boolean;
  models: PlazaModel[];
}
export interface PlazaData {
  description: string;
  cn_note?: string;
  cn_prefixes?: string[];
  groups: PlazaGroup[];
}

/** 把接口原始返回解开为 PlazaData；支持 `{ code, data }` 包裹或直接对象。形状不对返回 null。 */
export function unwrapPlaza(raw: unknown): PlazaData | null {
  if (!raw || typeof raw !== "object") return null;
  const obj = raw as Record<string, unknown>;
  const body = obj.data && typeof obj.data === "object" ? (obj.data as Record<string, unknown>) : obj;
  const groups = body.groups;
  if (!Array.isArray(groups)) return null;
  return {
    description: typeof body.description === "string" ? body.description : "",
    cn_note: typeof body.cn_note === "string" ? body.cn_note : undefined,
    cn_prefixes: Array.isArray(body.cn_prefixes)
      ? (body.cn_prefixes as unknown[]).filter((p): p is string => typeof p === "string")
      : undefined,
    groups: groups as PlazaGroup[],
  };
}

export function billingMode(model: PlazaModel): string {
  return model.pricing?.billing_mode || BILLING_TOKEN;
}

/** 分组对某模型的生效倍率：生图 / 视频分组开启独立倍率时覆盖分组倍率，其余用分组倍率。 */
export function modelRate(group: PlazaGroup, model: PlazaModel): number {
  const mode = billingMode(model);
  if (mode === BILLING_IMAGE && group.image_rate_independent) return group.image_rate_multiplier ?? 1;
  if (mode === BILLING_VIDEO && group.video_rate_independent) return group.video_rate_multiplier ?? 1;
  return group.rate_multiplier;
}

/** 美元价格：保留 6 位有效数字，去掉目录价的长尾小数。null → "-"。 */
export function formatUsd(scaled: number | null | undefined): string {
  if (scaled == null || !Number.isFinite(scaled)) return "-";
  if (scaled === 0) return "$0";
  return `$${Number(scaled.toPrecision(6))}`;
}

/** 实付 token 单价（每百万）。 */
export function paidTokenPrice(value: number | null | undefined, rate: number): string {
  if (value == null) return "-";
  return formatUsd(value * rate * PER_MILLION);
}

/** 实付按次 / 按张 / 按条单价（不换算为百万）。 */
export function paidUnitPrice(value: number | null | undefined, rate: number): string {
  if (value == null) return "-";
  return formatUsd(value * rate);
}

/** 官方参考 token 单价（每百万，不乘分组倍率）。 */
export function officialTokenPrice(value: number | null | undefined): string {
  if (value == null) return "-";
  return formatUsd(value * PER_MILLION);
}

type TokenBase = Pick<
  PlazaInterval,
  "input_price" | "output_price" | "cache_write_price" | "cache_write_1h_price" | "cache_write_12h_price" | "cache_read_price"
>;

/** 把一个档位的绝对价 / 倍率解析成实收单价（不含分组倍率），与站内口径一致。 */
export function resolveInterval(iv: PlazaInterval, base: TokenBase): PlazaInterval {
  const price = (
    absolute: number | null | undefined,
    multiplier: number | null | undefined,
    fallback: number | null | undefined,
  ) => absolute ?? (fallback == null ? null : fallback * (multiplier ?? 1));
  return {
    ...iv,
    input_price: price(iv.input_price, iv.input_multiplier, base.input_price),
    output_price: price(iv.output_price, iv.output_multiplier, base.output_price),
    cache_write_price: price(iv.cache_write_price, iv.cache_write_multiplier, base.cache_write_price),
    cache_write_1h_price:
      iv.cache_write_1h_price ?? iv.cache_write_price ?? price(null, iv.cache_write_multiplier, base.cache_write_1h_price),
    cache_write_12h_price:
      iv.cache_write_12h_price ??
      (base.cache_write_12h_price == null ? null : iv.cache_write_price ?? price(null, iv.cache_write_multiplier, base.cache_write_12h_price)),
    cache_read_price: price(iv.cache_read_price, iv.cache_read_multiplier, base.cache_read_price),
  };
}

export function sortByContext(intervals: PlazaInterval[]): PlazaInterval[] {
  return [...intervals].sort((a, b) => a.min_tokens - b.min_tokens);
}

/** token 模式的档位（解析后的实收单价，不含倍率）；无档位时从主价构造单档。 */
export function tokenIntervals(model: PlazaModel): PlazaInterval[] {
  const p = model.pricing;
  if (!p) return [];
  const list = sortByContext(p.intervals ?? []);
  if (list.length > 0) return list.map((iv) => resolveInterval(iv, p));
  return [
    resolveInterval(
      {
        min_tokens: 0,
        max_tokens: null,
        input_price: p.input_price,
        output_price: p.output_price,
        cache_write_price: p.cache_write_price,
        cache_read_price: p.cache_read_price,
        per_request_price: p.per_request_price,
      },
      p,
    ),
  ];
}

export function officialIntervals(model: PlazaModel): PlazaInterval[] {
  return sortByContext(model.official_pricing?.intervals ?? []);
}

export function formatTokenCount(n: number): string {
  const trim = (v: number) => String(Math.round(v * 100) / 100);
  if (n >= 1_000_000) return `${trim(n / 1_000_000)}M`;
  if (n >= 1_000) return `${trim(n / 1_000)}K`;
  return String(n);
}

/** 档位标签：优先后端 tier_label，否则按区间生成。单档（无上限且从 0 起）返回空串。 */
export function tierLabel(iv: PlazaInterval): string {
  if (iv.tier_label) return iv.tier_label;
  if (iv.min_tokens === 0 && iv.max_tokens == null) return "";
  return iv.max_tokens == null ? `>${formatTokenCount(iv.min_tokens)}` : `≤${formatTokenCount(iv.max_tokens)}`;
}

/** 平台段的推荐展示顺序；表里没出现的平台排在后面，并按字母序兜底。 */
const PLATFORM_ORDER = ["openai", "anthropic", "gemini", "grok", "deepseek", "zhipu", "kimi", "minimax", "composite"];

export function sortSegments(segments: string[]): string[] {
  const rank = (p: string) => {
    const i = PLATFORM_ORDER.indexOf(p);
    return i === -1 ? PLATFORM_ORDER.length : i;
  };
  return [...segments].sort((a, b) => rank(a) - rank(b) || a.localeCompare(b));
}

/** 全部分组里出现过的平台（原样取分组 platform 字段，已排序），用于平台标签行。 */
export function visibleSegments(groups: PlazaGroup[]): string[] {
  const set = new Set<string>();
  for (const g of groups) set.add(g.platform);
  return sortSegments([...set]);
}

/** 按平台筛分组；platform = "all" 返回全部。 */
export function groupsForSegment(groups: PlazaGroup[], platform: string): PlazaGroup[] {
  if (platform === "all") return groups;
  return groups.filter((g) => g.platform === platform);
}

/** 关键字过滤：保留名称命中的模型；分组名本身命中时保留整组。空关键字不过滤。 */
export function searchGroups(groups: PlazaGroup[], query: string): PlazaGroup[] {
  const q = query.trim().toLowerCase();
  if (!q) return groups;
  const out: PlazaGroup[] = [];
  for (const g of groups) {
    if (g.name.toLowerCase().includes(q)) {
      out.push(g);
      continue;
    }
    const models = g.models.filter((m) => m.name.toLowerCase().includes(q));
    if (models.length > 0) out.push({ ...g, models });
  }
  return out;
}

export interface PlazaTier {
  context: string;
  input: string;
  output: string;
  cacheWrite: string;
  cacheRead: string;
  cacheExtra: string;
  official: { input: string; output: string; cacheWrite: string; cacheRead: string } | null;
}
export interface LanguageModelView {
  key: string;
  name: string;
  badges: string[];
  tiers: PlazaTier[];
}
export interface UnitModelView {
  key: string;
  name: string;
  badges: string[];
  price: string;
  official: string | null;
}
export interface GroupView {
  id: number;
  name: string;
  description: string;
  segment: string;
  rateLabel: string;
  modelCount: number;
  language: LanguageModelView[];
  image: UnitModelView[];
  video: UnitModelView[];
}

function unitBadges(group: PlazaGroup, model: PlazaModel): string[] {
  const badges: string[] = [];
  const mode = billingMode(model);
  if (mode === BILLING_IMAGE) badges.push(group.image_rate_independent ? `图片 ×${group.image_rate_multiplier}` : "每张");
  if (mode === BILLING_VIDEO) badges.push(group.video_rate_independent ? `视频 ×${group.video_rate_multiplier}` : "每条");
  for (const p of model.time_pricing?.periods ?? []) {
    const clock = (v: string) => v.replace(/^(\d{2}:\d{2}):00$/, "$1");
    badges.push(`${clock(p.start_time)}–${clock(p.end_time)} ×${p.multiplier}`);
  }
  return badges;
}

/** 配置价高于官方目录价时隐藏官方参考价：口径不可比，并排会被读成「比官方还贵」。 */
function hidesOfficial(model: PlazaModel): boolean {
  const base = tokenIntervals(model)[0]?.input_price ?? model.pricing?.input_price;
  const official = model.official_pricing?.input_price;
  return base != null && official != null && base > official;
}

function officialAt(model: PlazaModel, iv: PlazaInterval): PlazaInterval | null {
  return officialIntervals(model).find((o) => o.min_tokens === iv.min_tokens) ?? null;
}

function languageTiers(group: PlazaGroup, model: PlazaModel, showOfficial: boolean): PlazaTier[] {
  const rate = modelRate(group, model);
  const mode = billingMode(model);
  // 按次语言模型（无 token 档位）：合并成一行，价格放输入列，其余列留空。
  if (mode !== BILLING_TOKEN) {
    const p = model.pricing;
    const value = p?.per_request_price ?? p?.image_input_price ?? p?.input_price;
    return [
      {
        context: "",
        input: `${paidUnitPrice(value, rate)} / 次`,
        output: "-",
        cacheWrite: "-",
        cacheRead: "-",
        cacheExtra: "",
        official: null,
      },
    ];
  }
  const canShowOfficial = showOfficial && !hidesOfficial(model);
  const hasRealIntervals = (model.pricing?.intervals?.length ?? 0) > 0;
  return tokenIntervals(model).map((iv) => {
    // Single flat tier aligns with official_pricing directly; multi-tier aligns by min_tokens.
    const official = canShowOfficial
      ? hasRealIntervals
        ? officialAt(model, iv)
        : (model.official_pricing as PlazaInterval | null)
      : null;
    const extras: string[] = [];
    if (iv.cache_write_1h_price != null) extras.push(`1h ${paidTokenPrice(iv.cache_write_1h_price, rate)}`);
    if (iv.cache_write_12h_price != null) extras.push(`12h ${paidTokenPrice(iv.cache_write_12h_price, rate)}`);
    return {
      context: tierLabel(iv),
      input: paidTokenPrice(iv.input_price, rate),
      output: paidTokenPrice(iv.output_price, rate),
      cacheWrite: paidTokenPrice(iv.cache_write_price, rate),
      cacheRead: paidTokenPrice(iv.cache_read_price, rate),
      cacheExtra: extras.join(" · "),
      official: official
        ? {
            input: officialTokenPrice(official.input_price),
            output: officialTokenPrice(official.output_price),
            cacheWrite: officialTokenPrice(official.cache_write_price),
            cacheRead: officialTokenPrice(official.cache_read_price),
          }
        : null,
    };
  });
}

function unitView(group: PlazaGroup, model: PlazaModel, showOfficial: boolean): UnitModelView {
  const rate = modelRate(group, model);
  const p = model.pricing;
  const value = p?.per_request_price ?? p?.image_input_price ?? p?.input_price;
  const official =
    showOfficial && !hidesOfficial(model) && model.official_pricing?.input_price != null
      ? `${officialTokenPrice(model.official_pricing.input_price)} /M`
      : null;
  return { key: `${model.platform}:${model.name}`, name: model.name, badges: unitBadges(group, model), price: paidUnitPrice(value, rate), official };
}

/** 把一个分组整理成可渲染的视图：语言表 + 生图表 + 视频表，各自已按展示规则换算。 */
export function buildGroupView(group: PlazaGroup, showOfficial: boolean): GroupView {
  const language: LanguageModelView[] = [];
  const image: UnitModelView[] = [];
  const video: UnitModelView[] = [];
  for (const model of group.models) {
    const mode = billingMode(model);
    if (mode === BILLING_IMAGE) {
      image.push(unitView(group, model, showOfficial));
    } else if (mode === BILLING_VIDEO) {
      video.push(unitView(group, model, showOfficial));
    } else {
      language.push({
        key: `${model.platform}:${model.name}`,
        name: model.name,
        badges: unitBadges(group, model),
        tiers: languageTiers(group, model, showOfficial),
      });
    }
  }
  return {
    id: group.id,
    name: group.name,
    description: group.description,
    segment: group.platform,
    rateLabel: `×${group.rate_multiplier}`,
    modelCount: group.models.length,
    language,
    image,
    video,
  };
}

/** 平台段的展示名：已知平台用规范大小写，其余首字母大写。 */
const PLATFORM_LABEL: Record<string, string> = {
  openai: "OpenAI",
  anthropic: "Anthropic",
  gemini: "Gemini",
  grok: "Grok",
  deepseek: "DeepSeek",
  zhipu: "Zhipu GLM",
  kimi: "Kimi",
  minimax: "MiniMax",
  composite: "Composite",
  antigravity: "Antigravity",
};

export function segmentLabel(segment: string): string {
  if (segment === "all") return "全部";
  return PLATFORM_LABEL[segment] ?? segment.charAt(0).toUpperCase() + segment.slice(1);
}

// Home pricing scope: the admin's recommended groups (the same list that narrows
// the create-key dialog) decide which groups the public price list opens with.
// An empty selection, or one that matches nothing in the public payload, keeps
// every group so the section is never blank.
export function restrictGroups(
  groups: PlazaGroup[],
  recommendedIds: readonly number[] | null | undefined,
): PlazaGroup[] {
  if (!Array.isArray(recommendedIds) || recommendedIds.length === 0) return groups;
  const wanted = new Set(recommendedIds);
  const picked = groups.filter((group) => wanted.has(group.id));
  return picked.length > 0 ? picked : groups;
}
