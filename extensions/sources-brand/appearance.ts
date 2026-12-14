import { DEFAULT_THEME_COLOR, THEME_COLOR_KEY, THEME_MODE_KEY, isThemeColor, resolvePalette, variablesFor, type ThemeColor } from './tokens.mjs'
import { normalizeNeutral, resolveNeutral, type ThemeNeutral } from './neutrals'

export type ColorMode = 'light' | 'dark' | 'system'
export type AppearanceChoice = { color: ThemeColor | ''; mode: ColorMode | '' }
export interface AppearanceState {
  readonly color: ThemeColor
  readonly mode: ColorMode
  readonly neutral?: ThemeNeutral
  readonly isDark: boolean
  readonly storageAvailable: boolean
  readonly customizable?: boolean
  readonly hasOverrides?: boolean
}
export interface SiteAppearance {
  console_theme_color?: string
  console_theme_neutral?: string
  console_theme_mode?: string
  console_theme_customizable?: boolean
}
export const SITE_THEME_KEY = 'sources:site-appearance'
export const PERSONAL_THEME_KEY = 'sources:personal-appearance'
export const isColorMode = (key: unknown): key is ColorMode => key === 'light' || key === 'dark' || key === 'system'
export function normalizeChoice(value?: Partial<AppearanceChoice> | null): AppearanceChoice {
  return { color: isThemeColor(value?.color) ? value.color : '', mode: isColorMode(value?.mode) ? value.mode : '' }
}

// Shared by the console and same-origin Portal pages. Only explicit selections
// produce change events. Server reads, OS changes and storage events never do.
export function createAppearance(win: Window) {
  const root = win.document.documentElement
  const media = win.matchMedia?.('(prefers-color-scheme: dark)')
  const modernMediaEvents = typeof media?.addEventListener === 'function'
  const listeners = new Set<(value: AppearanceState) => void>()
  const changes = new Set<(patch: Partial<AppearanceChoice>) => void>()
  let defaults = { color: DEFAULT_THEME_COLOR, neutral: 'auto' as ThemeNeutral, mode: 'system' as ColorMode, customizable: true }
  // An administrator can still preview a personal theme. Never persist that
  // exemption as site policy for guests or other same-origin documents.
  let admin = false
  let configured = false
  let choice = normalizeChoice()
  let state: AppearanceState = { color: DEFAULT_THEME_COLOR, mode: 'system', isDark: false, storageAvailable: true }
  let disposed = false
  let appliedColor: ThemeColor | undefined
  let storageAvailable = true

  function apply() {
    if (disposed) return
    const customizable = admin || defaults.customizable
    const color = (customizable && choice.color) || defaults.color
    const mode = (customizable && choice.mode) || defaults.mode
    const isDark = mode === 'dark' || (mode === 'system' && (media?.matches ?? false))
    if (appliedColor !== color) {
      for (const [name, value] of Object.entries(variablesFor(color))) root.style.setProperty(name, value)
      root.dataset.themeColor = color
      appliedColor = color
    }
    const neutral = resolveNeutral(defaults.neutral, color)
    if (root.dataset.themeNeutral !== neutral) root.dataset.themeNeutral = neutral
    root.classList.toggle('dark', isDark)
    state = Object.freeze({ color, mode, neutral: defaults.neutral, isDark, storageAvailable, customizable, hasOverrides: !!(choice.color || choice.mode) })
    for (const listener of listeners) listener(state)
  }
  function setDefaults(settings: SiteAppearance) {
    defaults = {
      color: resolvePalette(settings.console_theme_color).key,
      neutral: normalizeNeutral(settings.console_theme_neutral),
      mode: isColorMode(settings.console_theme_mode) ? settings.console_theme_mode : 'system',
      customizable: settings.console_theme_customizable !== false,
    }
  }
  function sync() {
    try {
      if (!configured) {
        const site = win.localStorage.getItem(SITE_THEME_KEY)
        try { setDefaults(site ? JSON.parse(site) : {}) }
        catch { setDefaults({}) }
      }
      const saved = win.localStorage.getItem(THEME_MODE_KEY)
      const color = win.localStorage.getItem(THEME_COLOR_KEY)
      choice = { color: isThemeColor(color) ? color : '', mode: isColorMode(saved) ? saved : win.localStorage.getItem(PERSONAL_THEME_KEY) === 'system' ? 'system' : '' }
      storageAvailable = true
    } catch { storageAvailable = false }
    apply()
  }
  function persist(key: string, value: string | null): boolean {
    try {
      if (win.localStorage.getItem(key) !== value) {
        if (value === null) win.localStorage.removeItem(key)
        else win.localStorage.setItem(key, value)
      }
      return true
    } catch { return false }
  }
  function update(patch: Partial<AppearanceChoice>, fromUser: boolean) {
    if (disposed || (fromUser && !state.customizable)) return
    choice = normalizeChoice({ ...choice, ...patch })
    // Preserve the old system-mode contract (no `theme` key) while recording
    // an explicit system selection independently of inherited site defaults.
    const colorOK = patch.color === undefined || persist(THEME_COLOR_KEY, choice.color || null)
    const modeOK = patch.mode === undefined || (
      persist(PERSONAL_THEME_KEY, choice.mode === 'system' ? 'system' : null) &&
      persist(THEME_MODE_KEY, choice.mode === 'system' ? null : choice.mode || null)
    )
    storageAvailable = colorOK && modeOK
    apply()
    if (fromUser) for (const listener of changes) listener(patch)
  }
  function storageChanged(event: StorageEvent) {
    if (event.key !== null && ![THEME_COLOR_KEY, THEME_MODE_KEY, PERSONAL_THEME_KEY, SITE_THEME_KEY].includes(event.key)) return
    try { if (event.storageArea && event.storageArea !== win.localStorage) return } catch { return }
    sync()
  }
  function systemChanged() {
    if (state.mode === 'system') apply()
  }
  win.addEventListener('storage', storageChanged)
  win.addEventListener('pageshow', sync)
  if (modernMediaEvents) media.addEventListener('change', systemChanged)
  else media?.addListener?.(systemChanged)
  sync()

  return {
    get state() { return state },
    get choice() { return { ...choice } },
    configure(settings: SiteAppearance, isAdmin = false) {
      configured = true
      admin = isAdmin
      setDefaults(settings)
      // Cache only appearance keys, never the public settings document.
      const saved = {
        console_theme_color: defaults.color, console_theme_neutral: defaults.neutral,
        console_theme_mode: defaults.mode, console_theme_customizable: defaults.customizable,
      }
      storageAvailable = persist(SITE_THEME_KEY, JSON.stringify(saved))
      apply()
    },
    restore(saved: AppearanceChoice) { update(normalizeChoice(saved), false) },
    reset() { update({ color: '', mode: '' }, true) },
    setColor(key: unknown): boolean {
      if (disposed || !state.customizable || !isThemeColor(key)) return false
      update({ color: key }, true)
      return true
    },
    setMode(mode: ColorMode) {
      if (isColorMode(mode)) update({ mode }, true)
    },
    toggleDark() { this.setMode(state.isDark ? 'light' : 'dark') },
    onChange(listener: (patch: Partial<AppearanceChoice>) => void) {
      changes.add(listener)
      return () => { changes.delete(listener) }
    },
    subscribe(listener: (value: AppearanceState) => void) {
      listeners.add(listener)
      listener(state)
      return () => { listeners.delete(listener) }
    },
    dispose() {
      disposed = true
      win.removeEventListener('storage', storageChanged)
      win.removeEventListener('pageshow', sync)
      if (modernMediaEvents) media.removeEventListener('change', systemChanged)
      else media?.removeListener?.(systemChanged)
      listeners.clear()
      changes.clear()
    },
  }
}

let instance: ReturnType<typeof createAppearance> | undefined
export function appearance() { return instance ??= createAppearance(window) }
export function disposeAppearance() { instance?.dispose(); instance = undefined }
if (import.meta.hot) import.meta.hot.dispose(disposeAppearance)
