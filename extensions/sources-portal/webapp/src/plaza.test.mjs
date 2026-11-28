// Pure-function tests for the home pricing plaza display layer.
// Run (Node 23.6+ strips TS types natively; CI uses Node 24):
//   node --test extensions/sources-portal/webapp/src/plaza.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  unwrapPlaza,
  formatUsd,
  paidTokenPrice,
  paidUnitPrice,
  officialTokenPrice,
  modelRate,
  tokenIntervals,
  tierLabel,
  formatTokenCount,
  visibleSegments,
  groupsForSegment,
  searchGroups,
  buildGroupView,
  restrictGroups,
  sortSegments,
  segmentLabel,
} from "./plaza.ts";

// Neutral fixtures only — no real group or vendor names.
function tokenModel(name, over = {}) {
  return {
    name,
    platform: over.platform || "openai",
    pricing: {
      billing_mode: "token",
      input_price: 4e-6,
      output_price: 2e-5,
      cache_write_price: 5e-6,
      cache_read_price: 4e-7,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: over.intervals || [],
    },
    official_pricing: over.official ?? {
      input_price: 1e-5,
      output_price: 3e-5,
      cache_write_price: 1.2e-5,
      cache_read_price: 1e-6,
    },
    long_context_basis: over.basis,
  };
}
function group(over = {}) {
  return {
    id: over.id ?? 1,
    name: over.name ?? "Group One",
    description: over.description ?? "",
    platform: over.platform ?? "openai",
    subscription_type: "standard",
    rate_multiplier: over.rate ?? 0.5,
    image_rate_independent: over.imageIndep ?? false,
    image_rate_multiplier: over.imageRate ?? 1,
    video_rate_independent: over.videoIndep ?? false,
    video_rate_multiplier: over.videoRate ?? 1,
    long_context_pricing_enabled: true,
    models: over.models ?? [tokenModel("model-a")],
  };
}

test("unwrapPlaza handles code/data wrapper and bare object", () => {
  assert.equal(unwrapPlaza({ code: 0, data: { groups: [] } })?.groups.length, 0);
  assert.equal(unwrapPlaza({ description: "d", groups: [group()] })?.groups.length, 1);
});

test("unwrapPlaza rejects bad shapes", () => {
  assert.equal(unwrapPlaza(null), null);
  assert.equal(unwrapPlaza({ groups: "nope" }), null);
  assert.equal(unwrapPlaza("string"), null);
  assert.equal(unwrapPlaza({ code: 1, message: "x" }), null);
});

test("formatUsd keeps 6 significant digits, handles 0 and null", () => {
  assert.equal(formatUsd(null), "-");
  assert.equal(formatUsd(0), "$0");
  assert.equal(formatUsd(3), "$3");
  assert.equal(formatUsd(0.1 + 0.2), "$0.3"); // strips float noise
});

test("rate conversion: paid = unit x rate x 1e6 for token", () => {
  // input 4e-6, rate 0.5 => 4e-6 * 0.5 * 1e6 = 2
  assert.equal(paidTokenPrice(4e-6, 0.5), "$2");
  assert.equal(officialTokenPrice(1e-5), "$10");
  assert.equal(paidUnitPrice(0.06, 1), "$0.06"); // per-image, no per-million
  assert.equal(paidTokenPrice(null, 0.5), "-");
});

test("modelRate honours image/video independent rates", () => {
  const g = group({ imageIndep: true, imageRate: 2, rate: 0.5 });
  const img = { ...tokenModel("i"), pricing: { ...tokenModel("i").pricing, billing_mode: "image" } };
  const txt = tokenModel("t");
  assert.equal(modelRate(g, img), 2);
  assert.equal(modelRate(g, txt), 0.5);
});

test("multi-tier token model yields one tier per interval with context labels", () => {
  const m = tokenModel("gpt", {
    intervals: [
      { min_tokens: 0, max_tokens: 272000, tier_label: "≤272K", input_price: 4e-6, output_price: 2e-5, cache_write_price: 5e-6, cache_read_price: 4e-7, per_request_price: null },
      { min_tokens: 272000, max_tokens: null, tier_label: ">272K", input_price: 8e-6, output_price: 4e-5, cache_write_price: 1e-5, cache_read_price: 8e-7, per_request_price: null },
    ],
  });
  const tiers = tokenIntervals(m);
  assert.equal(tiers.length, 2);
  assert.equal(tierLabel(tiers[0]), "≤272K");
  assert.equal(tierLabel(tiers[1]), ">272K");
});

test("tierLabel generates labels and formatTokenCount scales", () => {
  assert.equal(formatTokenCount(272000), "272K");
  assert.equal(formatTokenCount(2_000_000), "2M");
  assert.equal(formatTokenCount(500), "500");
  assert.equal(tierLabel({ min_tokens: 0, max_tokens: null, input_price: 1, output_price: 1, cache_write_price: null, cache_read_price: null, per_request_price: null }), "");
  assert.equal(tierLabel({ min_tokens: 100000, max_tokens: null, input_price: 1, output_price: 1, cache_write_price: null, cache_read_price: null, per_request_price: null }), ">100K");
});

test("platform segments list uniquely, ordered, and filter groups", () => {
  const groups = [
    group({ id: 1, platform: "anthropic" }),
    group({ id: 2, platform: "openai" }),
    group({ id: 3, platform: "openai" }),
    group({ id: 4, platform: "grok" }),
  ];
  // de-duplicated, ordered by PLATFORM_ORDER
  assert.deepEqual(visibleSegments(groups), ["openai", "anthropic", "grok"]);
  // unknown platforms fall to the end, then alphabetical
  assert.deepEqual(sortSegments(["zzz", "grok", "openai", "aaa"]), ["openai", "grok", "aaa", "zzz"]);
  assert.equal(groupsForSegment(groups, "all").length, 4);
  assert.equal(groupsForSegment(groups, "openai").length, 2);
  assert.equal(groupsForSegment(groups, "anthropic").length, 1);
  assert.equal(segmentLabel("all"), "全部");
  assert.equal(segmentLabel("openai"), "OpenAI");
  assert.equal(segmentLabel("kimi"), "Kimi");
  assert.equal(segmentLabel("acme"), "Acme"); // unknown platform: title-cased
});

test("search filters by model name and keeps groups whose name matches", () => {
  const groups = [
    group({ id: 1, name: "Alpha", models: [tokenModel("gpt-5-sol"), tokenModel("gpt-5-terra")] }),
    group({ id: 2, name: "Beta", models: [tokenModel("claude-opus")] }),
  ];
  const sol = searchGroups(groups, "sol");
  assert.equal(sol.length, 1);
  assert.equal(sol[0].models.length, 1);
  assert.equal(searchGroups(groups, "beta").length, 1); // group-name hit keeps all its models
  assert.equal(searchGroups(groups, "beta")[0].models.length, 1);
  assert.equal(searchGroups(groups, "").length, 2); // empty = no filter
  assert.equal(searchGroups(groups, "zzz").length, 0);
});

test("buildGroupView splits image and video models under their own lists", () => {
  const img = { ...tokenModel("img-1"), pricing: { ...tokenModel("img-1").pricing, billing_mode: "image", per_request_price: 0.06 } };
  const vid = { ...tokenModel("vid-1"), pricing: { ...tokenModel("vid-1").pricing, billing_mode: "video", per_request_price: 0.1 } };
  const g = group({ rate: 0.5, imageIndep: true, imageRate: 1, models: [tokenModel("txt-1"), img, vid] });
  const view = buildGroupView(g, false);
  assert.equal(view.modelCount, 3);
  assert.equal(view.rateLabel, "×0.5");
  assert.equal(view.language.length, 1);
  assert.equal(view.image.length, 1);
  assert.equal(view.video.length, 1);
  // image rate independent (×1): 0.06 * 1, not per-million
  assert.equal(view.image[0].price, "$0.06");
  // video rate not independent: 0.1 * group rate 0.5 = 0.05
  assert.equal(view.video[0].price, "$0.05");
});

test("buildGroupView official toggle shows/hides reference prices", () => {
  const g = group({ rate: 0.5, models: [tokenModel("txt-1")] });
  const off = buildGroupView(g, false);
  const on = buildGroupView(g, true);
  assert.equal(off.language[0].tiers[0].official, null);
  assert.notEqual(on.language[0].tiers[0].official, null);
  assert.equal(on.language[0].tiers[0].official.input, "$10");
});

test("buildGroupView empty group yields empty lists", () => {
  const view = buildGroupView(group({ models: [] }), true);
  assert.equal(view.modelCount, 0);
  assert.equal(view.language.length, 0);
  assert.equal(view.image.length, 0);
  assert.equal(view.video.length, 0);
});

test("hidesOfficial: config price above catalog hides official", () => {
  // base input 1e-4 > official 1e-5 => official hidden even with toggle on
  const pricey = tokenModel("pricey", { official: { input_price: 1e-5, output_price: 1e-5, cache_write_price: null, cache_read_price: null } });
  pricey.pricing.input_price = 1e-4;
  const view = buildGroupView(group({ models: [pricey] }), true);
  assert.equal(view.language[0].tiers[0].official, null);
});

test("restrictGroups keeps only the recommended subset in payload order", () => {
  const groups = [group({ id: 3 }), group({ id: 1 }), group({ id: 2 })];
  assert.deepEqual(restrictGroups(groups, [1, 3]).map((g) => g.id), [3, 1]);
});

test("restrictGroups keeps every group when the list is empty or matches nothing", () => {
  const groups = [group({ id: 1 }), group({ id: 2 })];
  assert.deepEqual(restrictGroups(groups, []).map((g) => g.id), [1, 2]);
  assert.deepEqual(restrictGroups(groups, undefined).map((g) => g.id), [1, 2]);
  assert.deepEqual(restrictGroups(groups, [9]).map((g) => g.id), [1, 2]);
  assert.deepEqual(restrictGroups(groups, [1, 2, 9]).map((g) => g.id), [1, 2]);
});
