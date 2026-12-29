import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import test from 'node:test';

const { JSDOM } = createRequire(new URL('./webapp/package.json', import.meta.url))('jsdom');
const sprite = await readFile(new URL('./internal/portal/web/creation-platforms.svg', import.meta.url), 'utf8');
const { document } = new JSDOM(sprite, { contentType: 'image/svg+xml' }).window;

test('the Portal sprite mirrors every Main platform mark and its generic fallback', async () => {
  const source = await readFile(new URL('../../frontend/src/components/common/PlatformIcon.vue', import.meta.url), 'utf8');
  const template = new JSDOM(source).window.document.querySelector('template').content;
  const icons = template.querySelectorAll('svg');
  const ids = new Set();
  for (const icon of icons) {
    const condition = icon.getAttribute('v-if') || icon.getAttribute('v-else-if');
    const id = icon.hasAttribute('v-else') ? 'generic' : /^platform === '([a-z_]+)'$/.exec(condition)?.[1];
    assert.ok(id && !ids.has(id), 'each Main platform must have one distinct mark');
    ids.add(id);
    const symbol = document.getElementById(id);
    assert.equal(symbol?.localName, 'symbol', id);
    for (const attr of ['v-if', 'v-else-if', 'v-else', ':class']) icon.removeAttribute(attr);
    const attributes = element => Object.fromEntries([...element.attributes].map(attr => [attr.name, attr.value]));
    assert.deepEqual(attributes(symbol), { id, ...attributes(icon) });
    assert.equal(symbol.children.length, icon.children.length);
    for (const [index, path] of [...icon.children].entries()) {
      assert.ok(symbol.children[index].isEqualNode(path), 'mark changed for ' + id);
    }
  }
  assert.ok(ids.has('generic'));
  assert.equal(document.documentElement.children.length, ids.size);
});

test('only static SVG geometry can be used, without remote or active content', () => {
  assert.doesNotMatch(sprite, /<\?|<!|url\s*\(/i);
  const attributes = new Set(['xmlns', 'id', 'viewBox', 'fill', 'fill-rule', 'stroke', 'stroke-width',
    'stroke-linecap', 'stroke-linejoin', 'transform', 'd', 'cx', 'cy', 'r', 'x', 'y', 'width', 'height', 'rx']);
  for (const element of document.querySelectorAll('*')) {
    assert.equal(element.namespaceURI, 'http://www.w3.org/2000/svg');
    assert.match(element.localName, /^(svg|symbol|g|path|circle|rect)$/);
    for (const attr of element.attributes) {
      assert.ok(attributes.has(attr.name), attr.name);
      if (attr.name === 'stroke' || attr.name === 'fill') assert.match(attr.value, /^(none|currentColor)$/);
    }
  }
});
