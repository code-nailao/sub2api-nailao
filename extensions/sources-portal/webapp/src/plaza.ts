/** Portal only adapts the public response; shared modules own display calculations. */
import type { ModelPlazaGroup, ModelPlazaResponse } from "../../../sources-ui/model-plaza/types.ts";
export type PlazaGroup = ModelPlazaGroup;
export type PlazaData = ModelPlazaResponse;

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

/** 平台段的展示名：已知平台用规范大小写，其余首字母大写。 */
const PLATFORM_LABEL: Record<string, string> = {
  cn: "国模集合",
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
