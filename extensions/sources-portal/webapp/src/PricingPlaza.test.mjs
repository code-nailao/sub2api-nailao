// Run after installing the Portal webapp's locked dependencies:
// node --test extensions/sources-portal/webapp/src/PricingPlaza.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { createRenderer, nextTick } from "vue";
import { compileScript, parse } from "vue/compiler-sfc";
import ts from "typescript";

// Execute the component's actual setup and watchers with Vue's renderer. Child
// visuals and the template are irrelevant to this state transition; no DOM or
// duplicate filtering implementation is needed.
const source = await readFile(new URL("./PricingPlaza.vue", import.meta.url), "utf8");
const { descriptor } = parse(source, { filename: "PricingPlaza.vue" });
const compiled = compileScript(descriptor, { id: "pricing-plaza-regression" });
const javascript = ts.transpileModule(compiled.content, {
  compilerOptions: { target: ts.ScriptTarget.ESNext, module: ts.ModuleKind.ESNext },
}).outputText.replace(/from (["'])([^"']+)\1/g, (_, quote, specifier) => {
  const target = specifier.endsWith(".vue")
    ? "data:text/javascript,export default {}"
    : specifier === "./plaza"
      ? new URL("./plaza.ts", import.meta.url).href
      : import.meta.resolve(specifier);
  return `from ${JSON.stringify(target)}`;
});
const { default: PricingPlaza } = await import(
  `data:text/javascript;base64,${Buffer.from(javascript).toString("base64")}`
);

const groups = [
  { id: 1, name: "Recommended", platform: "openai", rate_multiplier: 1, models: [] },
  { id: 2, name: "Additional", platform: "anthropic", rate_multiplier: 1, models: [] },
];

async function mountPlaza(t) {
  t.mock.method(globalThis, "fetch", async (path) => ({
    ok: true,
    json: async () => ({
      data: path === "/api/v1/model-plaza" ? { groups } : { key_recommended_group_ids: [1] },
    }),
  }));
  let state;
  const app = createRenderer({
    createComment: () => ({}),
    insert() {},
    remove() {},
    parentNode: () => null,
    nextSibling: () => null,
  }).createApp({
    ...PricingPlaza,
    setup(props, context) {
      state = PricingPlaza.setup(props, context);
      return state;
    },
    render: () => null,
  });
  app.mount({});
  t.after(() => app.unmount());
  await new Promise(setImmediate);
  await nextTick();
  assert.equal(state.state.value, "ready");
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1]);
  return state;
}

test("returning to recommended groups clears a platform that is no longer available", async (t) => {
  const state = await mountPlaza(t);
  state.showAllGroups.value = true;
  await nextTick();
  state.selectPlatform("anthropic");
  await nextTick();
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [2]);

  state.showAllGroups.value = false;
  await nextTick();
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1]);
  assert.equal(state.platform.value, "all");
});

test("returning to recommended groups preserves a platform that remains available", async (t) => {
  const state = await mountPlaza(t);
  state.showAllGroups.value = true;
  await nextTick();
  state.selectPlatform("openai");
  await nextTick();

  state.showAllGroups.value = false;
  await nextTick();
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1]);
  assert.equal(state.platform.value, "openai");
});
