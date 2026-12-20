/** Portal only adapts the public response; shared modules own display calculations. */
import type { ModelPlazaGroup, ModelPlazaResponse } from "../../../sources-ui/model-plaza/types.ts";
export type PlazaGroup = ModelPlazaGroup;
export type PlazaData = ModelPlazaResponse;

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/** 接受直接目录或成功的包裹响应，错误码和无效结构返回 null。 */
export function unwrapPlaza(raw: unknown): PlazaData | null {
  if (!isRecord(raw) || ("code" in raw && raw.code !== 0)) return null;
  const body = "data" in raw ? raw.data : raw;
  if (!isRecord(body) || !Array.isArray(body.groups)) return null;
  return {
    description: typeof body.description === "string" ? body.description : "",
    cn_note: typeof body.cn_note === "string" ? body.cn_note : undefined,
    cn_prefixes: Array.isArray(body.cn_prefixes)
      ? (body.cn_prefixes as unknown[]).filter((p): p is string => typeof p === "string")
      : undefined,
    groups: body.groups,
  };
}
