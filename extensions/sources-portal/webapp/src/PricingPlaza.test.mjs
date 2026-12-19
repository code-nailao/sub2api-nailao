// Run after installing the Portal webapp's locked dependencies:
// node --test extensions/sources-portal/webapp/src/PricingPlaza.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { createRenderer, nextTick } from "vue";
import { compileScript, parse } from "vue/compiler-sfc";
import ts from "typescript";

// Test the Portal's anonymous data adapter. Shared rendering and interactions
// are exercised by the Main Vitest model plaza component suite.
const source = await readFile(new URL("./PricingPlaza.vue", import.meta.url), "utf8");
const { descriptor } = parse(source, { filename: "PricingPlaza.vue" });
const compiled = compileScript(descriptor, { id: "pricing-plaza-regression" });
const javascript = ts.transpileModule(compiled.content, {
  compilerOptions: { target: ts.ScriptTarget.ESNext, module: ts.ModuleKind.ESNext },
}).outputText.replace(/from (["'])([^"']+)\1/g, (_, quote, specifier) => {
  const target = specifier.endsWith(".vue")
    ? "data:text/javascript,export default {}"
    : specifier.startsWith(".")
      ? new URL(specifier.endsWith(".ts") ? specifier : `${specifier}.ts`, import.meta.url).href
      : import.meta.resolve(specifier);
  return `from ${JSON.stringify(target)}`;
});
const { default: PricingPlaza } = await import(
  `data:text/javascript;base64,${Buffer.from(javascript).toString("base64")}`
);

const catalog = [{ id: 1, name: "Public group", platform: "openai", models: [] }];

async function mountPlaza(t, { groups = catalog, settings = {}, modelStatus = 200, settingsStatus = 200 } = {}) {
  const calls = [];
  t.mock.method(globalThis, "fetch", async (path, options) => {
    calls.push({ path, options });
    assert.equal(options.credentials, "omit");
    const modelRequest = path === "/api/v1/model-plaza";
    assert.ok(modelRequest || path === "/api/v1/settings/public");
    const status = modelRequest ? modelStatus : settingsStatus;
    return {
      status, ok: status === 200,
      json: async () => ({ data: modelRequest ? { groups } : settings }),
    };
  });
  let state;
  const app = createRenderer({
    createComment: () => ({}), insert() {}, remove() {},
    parentNode: () => null, nextSibling: () => null,
  }).createApp({
    ...PricingPlaza,
    // The adapter renders its async states in the app; the test inspects the loaded data.
    setup(props, context) { state = PricingPlaza.setup(props, context); return state; },
    render: () => null,
  });
  app.mount({});
  t.after(() => app.unmount());
  assert.equal(state.state.value, "loading");
  await new Promise(setImmediate);
  await nextTick();
  assert.deepEqual(calls.map(({ path }) => path).sort(), ["/api/v1/model-plaza", "/api/v1/settings/public"]);
  assert.ok(calls.every(({ options }) => options.signal instanceof AbortSignal));
  return state;
}

test("loads the anonymous catalog and public settings for the shared view", async (t) => {
  const settings = { key_recommended_group_ids: [1, 999], key_recommended_label: "推荐", server_utc_offset: "+08:00" };
  const state = await mountPlaza(t, { settings });
  assert.equal(state.state.value, "ready");
  assert.deepEqual(state.data.value.groups, catalog);
  assert.deepEqual(state.publicSettings.value, settings);
  assert.equal(state.serverUtcOffset.value, "+08:00");
});

test("keeps an empty public catalog ready even when settings fail", async (t) => {
  const state = await mountPlaza(t, { groups: [], settingsStatus: 503 });
  assert.equal(state.state.value, "ready");
  assert.deepEqual(state.data.value.groups, []);
});

test("falls back to static pricing on malformed or unavailable catalogs", async (t) => {
  for (const scenario of [{ groups: null }, { modelStatus: 404 }, { modelStatus: 503 }]) {
    await t.test(JSON.stringify(scenario), async (t) => {
      const state = await mountPlaza(t, scenario);
      assert.equal(state.state.value, "fallback");
      assert.equal(state.data.value, null);
    });
  }
});

test("renders the catalog when public settings cannot be loaded", async (t) => {
  const state = await mountPlaza(t, { settingsStatus: 503 });
  assert.equal(state.state.value, "ready");
  assert.equal(state.publicSettings.value, null);
  assert.equal(state.serverUtcOffset.value, undefined);
});

test("copy reports success only after the clipboard resolves, and reports rejection", async (t) => {
  const state = await mountPlaza(t);
  let complete;
  const original = Object.getOwnPropertyDescriptor(globalThis.navigator, "clipboard");
  const clipboard = { writeText: () => new Promise((resolve) => { complete = resolve; }) };
  Object.defineProperty(globalThis.navigator, "clipboard", { configurable: true, value: clipboard });
  t.after(() => {
    if (original) Object.defineProperty(globalThis.navigator, "clipboard", original);
    else delete globalThis.navigator.clipboard;
  });
  const copying = state.copyModel("model-1");
  assert.equal(state.copyStatus.value, "");
  complete();
  await copying;
  assert.match(state.copyStatus.value, /已复制/);
  clipboard.writeText = async () => { throw new Error("Denied"); };
  await state.copyModel("model-2");
  assert.match(state.copyStatus.value, /复制失败/);
});
