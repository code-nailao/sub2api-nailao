export const DEFAULT_CONSOLE_CORNER_RADIUS = 8
export const MAX_CONSOLE_CORNER_RADIUS = 16

export function normalizeConsoleCornerRadius(value?: unknown): number {
  const radius = value ?? DEFAULT_CONSOLE_CORNER_RADIUS
  return typeof radius === 'number' && Number.isInteger(radius) && radius >= 0 && radius <= MAX_CONSOLE_CORNER_RADIUS
    ? radius
    : DEFAULT_CONSOLE_CORNER_RADIUS
}
