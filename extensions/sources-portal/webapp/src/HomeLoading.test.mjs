// node --test extensions/sources-portal/webapp/src/HomeLoading.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import { runInNewContext } from "node:vm";
import ts from "typescript";
import * as vue from "vue";
import { compileScript, parse } from "vue/compiler-sfc";

const read = (file) => readFile(new URL(file, import.meta.url), "utf8");
const { descriptor } = parse(await read("./App.vue"), { filename: "App.vue" });
const app = compileScript(descriptor, { id: "home-loading", inlineTemplate: true });
const entry = await read("./home-entry.ts");
const flush = () => new Promise(setImmediate);

// Exercise the actual entry and Vue template without a browser or a live Portal.
function run(source, context, imports) {
  const js = ts.transpileModule(source, {
    compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.CommonJS },
  }).outputText;
  const exports = {};
  runInNewContext(js, { ...context, exports, require: (name) => imports[name] });
  return exports.default;
}

function page(pathname = "/brand-home") {
  const elements = {
    "home-skeleton": { hidden: true, removeAttribute() { this.hidden = false; } },
    "home-boot-error": { classList: new Set() },
  };
  for (const id in elements) elements[id].remove = () => delete elements[id];
  return {
    elements, location: { pathname }, document: { getElementById: id => elements[id] },
    window: new EventTarget(), AbortSignal,
  };
}

const boot = (context, main) => run(entry, context, {
  "../../../sources-brand/appearance": { appearance() {} }, "./main": main,
});

test("only the public page keeps the HTML skeleton while Vue and styles load", async () => {
  const html = await read("../index.html");
  assert.match(html, /data-testid="home-skeleton"/);
  assert.match(html, /prefers-reduced-motion: no-preference/);
  assert.doesNotMatch(html, /<script(?![^>]* src="\/)|\bon(?:load|error)=/i);
  const admin = page("/admin/home");
  boot(admin, {});
  assert.ok(!admin.elements["home-skeleton"]);
  const home = page();
  const assets = Promise.withResolvers();
  boot(home, assets.promise);
  assert.equal(home.elements["home-skeleton"].hidden, false);
  assets.reject(new Error("unavailable"));
  await flush();
  assert.ok(!home.elements["home-skeleton"]);
  assert.ok(home.elements["home-boot-error"].classList.has("failed"));
});

test("the editor handles a failed UI chunk without stranding a blank page", async () => {
  const context = page("/admin/home");
  const assets = Promise.withResolvers();
  boot(context, { mounted: assets.promise });
  await flush();
  assert.ok(context.elements["home-boot-error"]);
  assets.reject(new Error("editor chunk unavailable"));
  await flush();
  assert.ok(context.elements["home-boot-error"].classList.has("failed"));
});

test("anonymous load retains one skeleton, exposes errors and retries in place", async (t) => {
  const context = page();
  boot(context, {});
  const skeleton = context.elements["home-skeleton"];
  const requests = [];
  context.fetch = (path, options) => {
    const request = Promise.withResolvers();
    requests.push({ path, options, ...request });
    return request.promise;
  };
  const App = run(app.content, context, {
    vue, "./Home.vue": { default: { render: () => vue.h("main") } },
  });
  const nodes = new Set();
  const instance = vue.createRenderer({
    createElement: tag => ({ tag }), createText: text => ({ text }), createComment: () => ({}),
    patchProp: (node, key, _, value) => { node[key] = value; },
    insert: node => nodes.add(node), remove: node => nodes.delete(node),
    setElementText: (node, text) => { node.text = text; },
    parentNode: () => null, nextSibling: node => [...nodes][[...nodes].indexOf(node) + 1],
  }).createApp(App);
  instance.mount({});
  t.after(() => instance.unmount());
  await flush();
  assert.equal(context.elements["home-boot-error"], undefined);
  assert.equal(skeleton.hidden, false);
  assert.ok(![...nodes].some(node => node.tag || node.text));
  for (const response of [{ ok: false, status: 503 }, { ok: true, status: 200 }]) {
    requests.at(-1).resolve({ ...response, json: async () => ({}) });
    await flush();
    assert.ok(skeleton.hidden);
    assert.ok([...nodes].some(node => node.role === "alert"));
    [...nodes].find(node => node.tag === "button").onClick();
    await flush();
    assert.equal(skeleton.hidden, false);
  }
  const config = JSON.parse(await read("../../internal/portal/home-default.json"));
  requests.at(-1).resolve({ ok: true, json: async () => ({ config, main_origin: "YOUR_MAIN_ORIGIN" }) });
  await flush();
  assert.equal(requests.length, 3);
  assert.ok(requests.every(r => r.path === "/public/home" && r.options.credentials === "omit"));
  assert.ok(!context.elements["home-skeleton"]);
  assert.ok([...nodes].some(node => node.tag === "main" && node.class === "home-ready"));
});
