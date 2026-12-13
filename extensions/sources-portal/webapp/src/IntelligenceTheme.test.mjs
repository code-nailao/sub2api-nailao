// node --test extensions/sources-portal/webapp/src/IntelligenceTheme.test.mjs
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { test } from 'node:test'
import postcss from 'postcss'

const read = file => readFile(new URL(file, import.meta.url), 'utf8')
const css = postcss.parse(await read('./intelligence.css'))

function value(selector, property) {
  let result
  css.walkRules(rule => {
    if (rule.selectors.includes(selector)) rule.walkDecls(property, decl => { result = decl.value })
  })
  assert.ok(result, `Missing ${selector} ${property}`)
  return result
}

test('the standalone document opts into shared console surfaces without overriding them', async () => {
  assert.match(await read('../intelligence.html'), /<body class="console-embed">/)
  assert.match(await read('./intelligence-main.ts'), /import ['"]\.\.\/\.\.\/\.\.\/sources-brand\/console-surfaces\.css['"]/)
  const shared = postcss.parse(await read('../../../sources-brand/console-surfaces.css'))
  const available = new Set()
  shared.walkDecls(/^--console-/, decl => {
    if (decl.parent.selector.includes('.console-embed')) available.add(decl.prop)
  })
  css.walkDecls(decl => {
    assert.doesNotMatch(decl.prop, /^--(?:console-|sources-button-)/)
    for (const token of decl.value.match(/--console-[\w-]+/g) ?? []) {
      assert.ok(available.has(token), `${token} is unavailable to the embedded page`)
    }
  })
})

test('panels, dialogs, tables and controls use the console surface hierarchy', () => {
  for (const [role, selectors] of Object.entries({
    page: ['body', '.app-header'],
    surface: ['.candy-card', '.art-card', '.bar-tooltip', 'dialog', '.appearance-panel', '.method-body table', '.plan-row', '.order-row', '.monitor-form input'],
    soft: ['.method-body th', '.art-viewport', '.art-loading-overlay', '.badge'],
    selected: ['.group-tabs button.active', '.preview-modes button[aria-pressed=true]', '.plan-row.is-editing'],
    hover: ['.icon-button:enabled:hover', '.preview-modes button:hover', '.method-body tbody tr:hover'],
  })) {
    for (const selector of selectors) assert.equal(value(selector, 'background'), `var(--console-${role})`, selector)
  }
  for (const [selector, state] of [['.primary-button', ''], ['.primary-button:enabled:hover', '-hover']]) {
    assert.equal(value(selector, 'background'), `var(--sources-button${state}-from)`)
    assert.equal(value(selector, 'color'), `var(--sources-button${state}-foreground)`)
  }
})

test('result markers stay distinct and independent of the selected brand in both modes', () => {
  for (const scope of ['body', '.dark body']) {
    const colors = ['.passed', '.incorrect', '.running', '.error'].map(selector => {
      const token = value(selector, 'background').match(/^var\((--it-bar-[\w-]+)\)$/)?.[1]
      assert.ok(token, selector)
      const color = value(scope, token)
      assert.match(color, /^#[\da-f]{6}$/i)
      return color
    })
    assert.equal(new Set(colors).size, colors.length)
  }
  assert.equal(value('.empty', 'background'), 'var(--console-line)')
  assert.match(value('.history-bar.running', 'background-image'), /repeating-linear-gradient/)
})
