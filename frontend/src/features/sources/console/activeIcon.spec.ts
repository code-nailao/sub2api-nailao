import { expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const styles = readFileSync(join(dirname(fileURLToPath(import.meta.url)), 'console.css'), 'utf8')

it('targets both native and custom active icons without recoloring labels or overriding SVG paint', () => {
  const row = document.createElement('div')
  row.className = 'sources-console'
  row.innerHTML = `<a class="sidebar-link sidebar-link-active"><svg></svg></a>
    <a class="sidebar-link sidebar-link-active"><span class="sidebar-svg-icon"><svg></svg></span><span class="sidebar-label"></span></a>
    <a class="sidebar-link"><span class="sidebar-svg-icon"></span></a>`
  const rule = styles.match(/([^{}\n]+)\s*\{\s*color: var\(--console-active-icon\);\s*\}/)
  expect(rule).not.toBeNull()
  expect([...row.querySelectorAll(rule![1])]).toEqual([row.querySelector('svg'), row.querySelector('.sidebar-svg-icon')])
})
