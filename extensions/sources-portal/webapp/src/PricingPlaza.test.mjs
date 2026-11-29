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
  const target = specifier.endsWith("/recommendationScope")
    ? new URL("../../../sources-ui/recommendationScope.ts", import.meta.url).href
    : specifier.endsWith("/observeGroupRows")
    ? observerModule
    : specifier.endsWith(".vue")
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

async function mountPlaza(t, { catalog = groups, recommended = [1], label } = {}) {
  t.mock.method(globalThis, "fetch", async (path) => ({
    ok: true,
    json: async () => ({
      data: path === "/api/v1/model-plaza" ? { groups: catalog } : {
        key_recommended_group_ids: recommended,
        key_recommended_label: label,
      },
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


test("platform counts deduplicate repeated offerings and follow the recommendation scope", async (t) => {
  const model = (name, platform) => ({ name, platform, pricing: null, official_pricing: null });
  const catalog = [
    { ...groups[0], models: [model("shared", "openai"), model("first", "openai")] },
    { ...groups[0], id: 3, name: "Second", models: [model("shared", "openai"), model("second", "openai")] },
    { ...groups[1], models: [model("shared", "anthropic")] },
  ];
  const state = await mountPlaza(t, { catalog });
  assert.equal(state.totalModels.value, 2);
  state.showAllGroups.value = true;
  await nextTick();
  assert.equal(state.totalModels.value, 4);
  assert.deepEqual(state.platformTabs.value, [
    { platform: "openai", count: 3 },
    { platform: "anthropic", count: 1 },
  ]);
  state.selectGroup(3);
  state.search.value = "second";
  await nextTick();
  assert.equal(state.totalModels.value, 4, "search/group filtering must not shrink the platform catalog counts");
});

test("group preview consumes measured layout and keeps selection separate from catalog visibility", async (t) => {
  const catalog = Array.from({ length: 8 }, (_, index) => ({
    ...groups[0], id: index + 1, name: `Group ${index + 1}`, rate_multiplier: 0.8 - index / 100,
  }));
  const state = await mountPlaza(t, { catalog, recommended: [] });
  assert.equal(state.visibleGroupTags.value.length, 8, "unmeasured lists must not be truncated");
  const input = { width: 300, gap: 8, leadingWidth: 60,
    groups: catalog.map((group) => ({ id: group.id, width: 70 })),
    selectedId: "all", moreWidth: () => 90 };
  state.groupLayout.value = fitGroupRows(input);
  await nextTick();
  assert.deepEqual(state.visibleGroupTags.value.map((group) => group.id), [1, 2, 3, 4, 5]);
  assert.equal(state.hiddenGroupCount.value, 3);
  assert.equal(state.visibleGroups.value.length, 8, "folding the controls must not filter the results");
  state.groupsExpanded.value = true;
  await nextTick();
  assert.equal(state.visibleGroupTags.value.length, 8);
  state.selectGroup(8);
  await nextTick();
  state.groupLayout.value = fitGroupRows({ ...input, selectedId: 8 });
  state.groupsExpanded.value = false;
  await nextTick();
  assert.deepEqual(state.visibleGroupTags.value.map((group) => group.id), [8, 1, 2, 3, 4]);
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [8]);
});

test("changing platform collapses the group preview", async (t) => {
  const state = await mountPlaza(t, { recommended: [] });
  state.groupsExpanded.value = true;
  state.selectPlatform("anthropic");
  await nextTick();
  assert.equal(state.groupsExpanded.value, false);
  assert.deepEqual(state.visibleGroupTags.value.map((group) => group.id), [2]);
});

test("uses the configured scope label and preserves search while clearing an unavailable selection", async (t) => {
  const catalog = groups.map((group) => ({ ...group, name: `Shared ${group.name}` }));
  const state = await mountPlaza(t, { catalog, label: "  自用推荐  " });
  assert.equal(state.recommendedLabel.value, "自用推荐");
  assert.equal(state.recommendedScopeActive.value, true);
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1]);

  state.showAllGroups.value = true;
  state.search.value = "Shared";
  await nextTick();
  state.selectGroup(2);
  await nextTick();
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [2]);

  state.showAllGroups.value = false;
  await nextTick();
  assert.equal(state.search.value, "Shared");
  assert.equal(state.platform.value, "all");
  assert.equal(state.activeGroupId.value, "all");
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1]);
});

test("uses the create-key default label for missing, blank or non-string settings", async (t) => {
  for (const label of [undefined, "", "  ", null, 42]) {
    await t.test(`label ${JSON.stringify(label)}`, async (t) => {
      const state = await mountPlaza(t, { label });
      assert.equal(state.recommendedLabel.value, "站长推荐");
    });
  }
});

test("keeps the recommendation scope available when it covers every visible group", async (t) => {
  const state = await mountPlaza(t, { recommended: [1, 2] });
  assert.equal(state.recommendedScopeActive.value, true);
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1, 2]);
  state.showAllGroups.value = true;
  await nextTick();
  assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1, 2]);
});

test("falls back to all groups without a recommendation that matches the public catalog", async (t) => {
  for (const recommended of [[], [999]]) {
    await t.test(`recommended ${JSON.stringify(recommended)}`, async (t) => {
      const state = await mountPlaza(t, { recommended });
      assert.equal(state.recommendedScopeActive.value, false);
      assert.deepEqual(state.visibleGroups.value.map((group) => group.id), [1, 2]);
    });
  }
});
