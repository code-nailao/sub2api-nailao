// Main, Portal and the test runner build independently. Each provides its own
// Nuxt UI Vite plugin; this module must not resolve dependencies through Main.
import { dirname, relative, resolve, sep } from 'node:path'

export function sourcesUiOptions(router) {
  return {
    router,
    experimental: { componentDetection: ['App'] },
    colorMode: false, // Sources owns mode, system changes and account sync.
    dts: false,
    autoImport: false,
    components: false,
    icon: { mode: 'svg', clientBundle: { scan: true } },
    ui: {
      colors: { primary: 'blue', neutral: 'gray', error: 'red', success: 'emerald', warning: 'amber' },
      button: {
        slots: { base: 'su-button justify-center font-medium', leadingIcon: 'shrink-0', trailingIcon: 'shrink-0' },
        variants: {
          size: {
            sm: { base: 'min-h-8 px-2.5 text-[13px]', leadingIcon: 'size-4', trailingIcon: 'size-4' },
            md: { base: 'min-h-9 px-3 text-sm', leadingIcon: 'size-4', trailingIcon: 'size-4' },
          },
        },
        compoundVariants: [
          { color: 'primary', variant: 'solid', class: 'su-button-solid' },
        ],
      },
      input: { slots: { base: 'su-field' } },
      textarea: { slots: { base: 'su-field' } },
      select: { slots: { base: 'su-field' } },
      badge: { slots: { base: 'su-badge font-medium' } },
      tooltip: { slots: { content: 'su-tooltip' } },
      card: { slots: { root: 'su-card' } },
      modal: { slots: { content: 'su-card' } },
      skeleton: { base: 'su-skeleton' },
    },
  }
}

// Tailwind 4 compiles SFC styles in isolation. Resolve @apply against the
// owning app's entry without importing a second copy of the generated CSS.
export function sourcesStyleReferences() {
  let entry
  return {
    name: 'sources:style-references',
    enforce: 'pre',
    configResolved({ root }) {
      entry = resolve(root, 'src/style.css')
    },
    transform(code, id) {
      if (!/@apply|\btheme\(/.test(code) || code.includes('@reference') || id.includes('/node_modules/')) return
      const file = id.split('?')[0]
      if (file === entry || !(file.endsWith('.css') || id.includes('type=style'))) return
      const from = relative(dirname(file), entry).split(sep).join('/')
      return { code: '@reference "./' + from + '";\n' + code, map: null }
    },
  }
}
