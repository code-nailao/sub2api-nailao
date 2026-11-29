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
  opencode_go: "OpenCode",
  typesafe: "TypeSafe / Jev",
  command_code: "Command Code",
  cline: "Cline",
};

export function defaultPlatformLabel(segment: string): string {
  return Object.prototype.hasOwnProperty.call(PLATFORM_LABEL, segment) ? PLATFORM_LABEL[segment] : (segment || "API");
}
