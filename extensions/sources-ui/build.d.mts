export function sourcesUiOptions(router: boolean): {
  router: boolean
  experimental: { componentDetection: string[] }
  colorMode: false
  dts: false
  autoImport: false
  components: false
  icon: { mode: 'svg'; clientBundle: { scan: true } }
  ui: { colors: { primary: 'blue'; neutral: 'gray' } }
}
export function sourcesStyleReferences(): {
  name: string
  enforce: 'pre'
  configResolved(config: { root: string }): void
  transform(code: string, id: string): { code: string; map: null } | undefined
}
