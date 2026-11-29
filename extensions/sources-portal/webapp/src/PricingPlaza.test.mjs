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
const rowsModule = new URL("../../../sources-ui/groupRows.ts", import.meta.url).href;
const observerSource = (await readFile(new URL("../../../sources-ui/observeGroupRows.ts", import.meta.url), "utf8"))
  .replace("'./groupRows'", JSON.stringify(rowsModule));
const observerJS = ts.transpileModule(observerSource, {
  compilerOptions: { target: ts.ScriptTarget.ESNext, module: ts.ModuleKind.ESNext },
}).outputText;
const observerModule = `data:text/javascript;base64,${Buffer.from(observerJS).toString("base64")}`;
const { fitGroupRows } = await import(rowsModule);

const source = await readFile(new URL("./PricingPlaza.vue", import.meta.url), "utf8");
const { descriptor } = parse(source, { filename: "PricingPlaza.vue" });
const compiled = compileScript(descriptor, { id: "pricing-plaza-regression" });
const javascript = ts.transpileModule(compiled.content, {
  compilerOptions: { target: ts.ScriptTarget.ESNext, module: ts.ModuleKind.ESNext },
}).outputText.replace(/from (["'])([^"']+)\1/g, (_, quote, specifier) => {
  const target = specifier.endsWith("/observeGroupRows")
    ? observerModule
    : specifier.endsWith(".vue")
    ? "data:text/javascript,export default {}"
    : specifier.startsWith(".")
      ? new URL(specifier.endsWith(".ts") ? specifier : `${specifier}.ts`, import.meta.url).href
      : import.meta.resolve(specifier);
  return `from ${JSON.stringify(target)}`;
});
const { default: PricingPlaza } = await import(
  `data:text/javascript;base64,${Buffer.from(javascript).toString("base64")}`
);

function model(name, platform = "openai", price = 4e-6) {
  return {
    name, platform,
    pricing: {
      billing_mode: "token", input_price: price, output_price: 8e-6,
      cache_write_price: null, cache_read_price: null, image_input_price: null,
      image_output_price: null, per_request_price: null, intervals: [],
    },
    official_pricing: null,
  };
}
function group(id, platform = "openai", overrides = {}) {
  return {
    id, name: `Group ${id}`, description: "", platform, subscription_type: "standard",
    rate_multiplier: 1, peak_rate_enabled: false, peak_start: "", peak_end: "", peak_rate_multiplier: 1,
    is_exclusive: false, image_rate_independent: false, image_rate_multiplier: 1,
    video_rate_independent: false, video_rate_multiplier: 1, long_context_pricing_enabled: true,
    models: [model(`model-${id}`, platform)], ...overrides,
  };
}
const groups = [group(1), group(2, "anthropic")];

async function mountPlaza(t, { catalog = groups, recommended = [1], label, publicFields = {} } = {}) {
  t.mock.method(globalThis, "fetch", async (path, options) => {
    assert.equal(options.credentials, "omit");
    assert.ok(["/api/v1/model-plaza", "/api/v1/settings/public"].includes(path));
    return {
      ok: true,
      json: async () => ({ data: path === "/api/v1/model-plaza"
        ? { groups: catalog, ...publicFields }
        : { key_recommended_group_ids: recommended, key_recommended_label: label } }),
    };
  });
  let state;
  const app = createRenderer({
    createComment: () => ({}), insert() {}, remove() {},
    parentNode: () => null, nextSibling: () => null,
  }).createApp({
    ...PricingPlaza,
    setup(props, context) { state = PricingPlaza.setup(props, context); return state; },
    render: () => null,
  });
  app.mount({});
  t.after(() => app.unmount());
  await new Promise(setImmediate);
  await nextTick();
  assert.equal(state.state.value, "ready");
  return state;
}
const visibleGroupIds = (state) => state.filteredRows.value.map((row) => row.primary.group.id);

test("Portal keeps its recommended default and initially shows official prices", async (t) => {
  const state = await mountPlaza(t);
  assert.equal(state.groupScope.value, "recommended");
  assert.equal(state.showOfficial.value, true);
  assert.deepEqual(visibleGroupIds(state), [1]);
});

test("returning to recommendations clears an unavailable platform", async (t) => {
  const state = await mountPlaza(t);
  state.groupScope.value = "all";
  await nextTick();
  state.selectPlatform("anthropic");
  await nextTick();
  assert.deepEqual(visibleGroupIds(state), [2]);
  state.groupScope.value = "recommended";
  await nextTick();
  assert.equal(state.platform.value, "all");
  assert.deepEqual(visibleGroupIds(state), [1]);
});

test("returning to recommendations preserves an available platform", async (t) => {
  const state = await mountPlaza(t);
  state.groupScope.value = "all";
  await nextTick();
  state.selectPlatform("openai");
  state.groupScope.value = "recommended";
  await nextTick();
  assert.equal(state.platform.value, "openai");
  assert.deepEqual(visibleGroupIds(state), [1]);
});

test("shared rows deduplicate offerings and use the cheapest group only inside the selected scope", async (t) => {
  const catalog = [
    group(1, "openai", { models: [model("shared")], rate_multiplier: 0.5 }),
    group(3, "openai", { models: [model("shared")], rate_multiplier: 0.1 }),
    group(2, "anthropic", { models: [model("shared", "anthropic")] }),
  ];
  const state = await mountPlaza(t, { catalog, recommended: [1, 999] });
  assert.equal(state.totalModels.value, 1);
  assert.equal(state.filteredRows.value[0].primary.group.id, 1);
  state.groupScope.value = "all";
  await nextTick();
  assert.equal(state.totalModels.value, 2);
  assert.deepEqual(state.platformTabs.value, [{ platform: "openai", count: 1 }, { platform: "anthropic", count: 1 }]);
  assert.equal(state.filteredRows.value[0].primary.group.id, 3);
  assert.deepEqual(state.filteredRows.value[0].offerings.map((offering) => offering.group.id), [3, 1]);
  state.selectGroup(1);
  await nextTick();
  assert.equal(state.filteredRows.value.length, 1);
  assert.equal(state.filteredRows.value[0].primary.group.id, 1);
  assert.equal(state.filteredRows.value[0].offerings.length, 1);
  assert.equal(state.totalModels.value, 2, "group filtering does not change the scoped catalog counts");
});

test("public domestic prefixes classify model rows, section notes and group filters exactly as Main", async (t) => {
  const catalog = [
    group(1, "openai", { models: [model("remote-model"), model("local-one")] }),
    group(2, "openai", { models: [model("local-two")] }),
    group(3, "deepseek", { models: [model("local-three", "deepseek")] }),
  ];
  const state = await mountPlaza(t, { catalog, recommended: [], publicFields: { cn_prefixes: ["local"], cn_note: "Public custom note" } });
  assert.deepEqual(state.platformTabs.value, [
    { platform: "openai", count: 1 }, { platform: "cn", count: 2 }, { platform: "deepseek", count: 1 },
  ]);
  assert.equal(state.visibleSections.value.find((section) => section.platform === "cn").note, "Public custom note");
  state.selectPlatform("cn");
  await nextTick();
  assert.deepEqual(state.filteredRows.value.map((row) => row.name), ["local-one", "local-two"]);
  assert.deepEqual(state.segmentGroups.value.map((group) => group.id), [2]);
  state.selectGroup(2);
  await nextTick();
  assert.equal(state.platform.value, "cn");
  assert.deepEqual(state.filteredRows.value.map((row) => row.name), ["local-two"]);
});

test("search matches model names only, just as Main does", async (t) => {
  const state = await mountPlaza(t, { recommended: [] });
  state.search.value = "Group 1";
  await nextTick();
  assert.deepEqual(state.filteredRows.value, []);
  state.search.value = "MODEL-1";
  await nextTick();
  assert.deepEqual(state.filteredRows.value.map((row) => row.name), ["model-1"]);
  assert.equal(state.totalModels.value, 2);
});

test("group control folding does not remove model rows and retains a selected later group", async (t) => {
  const catalog = Array.from({ length: 8 }, (_, index) => group(index + 1));
  const state = await mountPlaza(t, { catalog, recommended: [] });
  assert.equal(state.visibleGroupTags.value.length, 8);
  const input = { width: 300, gap: 8, leadingWidth: 60,
    groups: catalog.map((group) => ({ id: group.id, width: 70 })), selectedId: "all", moreWidth: () => 90 };
  state.groupLayout.value = fitGroupRows(input);
  await nextTick();
  assert.deepEqual(state.visibleGroupTags.value.map((group) => group.id), [1, 2, 3, 4, 5]);
  assert.equal(state.hiddenGroupCount.value, 3);
  assert.equal(state.filteredRows.value.length, 8);
  state.groupsExpanded.value = true;
  await nextTick();
  assert.equal(state.visibleGroupTags.value.length, 8);
  state.selectGroup(8);
  await nextTick();
  state.groupLayout.value = fitGroupRows({ ...input, selectedId: 8 });
  state.groupsExpanded.value = false;
  await nextTick();
  assert.deepEqual(state.visibleGroupTags.value.map((group) => group.id), [8, 1, 2, 3, 4]);
  assert.deepEqual(visibleGroupIds(state), [8]);
});

test("changing platform collapses the group preview", async (t) => {
  const state = await mountPlaza(t, { recommended: [] });
  state.groupsExpanded.value = true;
  state.selectPlatform("anthropic");
  await nextTick();
  assert.equal(state.groupsExpanded.value, false);
  assert.deepEqual(state.visibleGroupTags.value.map((group) => group.id), [2]);
});

test("scope switches preserve search and clear unavailable group selection", async (t) => {
  const state = await mountPlaza(t, { label: "  自用推荐  " });
  assert.equal(state.recommendedLabel.value, "自用推荐");
  state.groupScope.value = "all";
  state.search.value = "model";
  await nextTick();
  state.selectGroup(2);
  await nextTick();
  state.groupScope.value = "recommended";
  await nextTick();
  assert.equal(state.search.value, "model");
  assert.equal(state.platform.value, "all");
  assert.equal(state.activeGroupId.value, "all");
  assert.deepEqual(visibleGroupIds(state), [1]);
});

test("uses the shared default label for missing, blank or non-string settings", async (t) => {
  for (const label of [undefined, "", "  ", null, 42]) {
    await t.test(`label ${JSON.stringify(label)}`, async (t) => {
      const state = await mountPlaza(t, { label });
      assert.equal(state.recommendedLabel.value, "站长推荐");
    });
  }
});

test("keeps recommendations available when they cover every visible group", async (t) => {
  const state = await mountPlaza(t, { recommended: [1, 2] });
  assert.equal(state.recommendedScopeActive.value, true);
  assert.deepEqual(visibleGroupIds(state), [1, 2]);
});

test("falls back to all groups without a visible recommendation match", async (t) => {
  for (const recommended of [[], [999]]) {
    await t.test(`recommended ${JSON.stringify(recommended)}`, async (t) => {
      const state = await mountPlaza(t, { recommended });
      assert.equal(state.recommendedScopeActive.value, false);
      assert.deepEqual(visibleGroupIds(state), [1, 2]);
    });
  }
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
