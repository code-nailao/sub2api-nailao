import { test } from "node:test";
import assert from "node:assert/strict";
import { unwrapPlaza } from "./plaza.ts";
import { buildPlazaRows } from "../../../sources-ui/model-plaza/plazaDisplay.ts";

const catalog = {
  description: "Public catalog",
  cn_note: "Custom note",
  cn_prefixes: ["local"],
  groups: [{
    id: 1, name: "Visible group", platform: "openai", rate_multiplier: 0.5,
    user_rate_multiplier: 0.25, image_rate_independent: true, image_rate_multiplier: 2,
    models: [{
      name: "local-model", platform: "openai", long_context_basis: "marginal",
      time_pricing: { timezone: "UTC", weekdays_only: true, periods: [] },
      pricing: { billing_mode: "token", input_price: 4e-6, intervals: [] },
      official_pricing: { input_price: 8e-6, cache_write_12h_price: 1e-5 },
    }],
  }],
};

test("unwrapPlaza accepts bare and wrapped responses without replacing the authorized groups", () => {
  for (const response of [catalog, { code: 0, data: catalog }]) {
    const parsed = unwrapPlaza(response);
    assert.equal(parsed.groups, catalog.groups);
    assert.equal(parsed.description, catalog.description);
    assert.equal(parsed.cn_note, catalog.cn_note);
    assert.deepEqual(parsed.cn_prefixes, ["local"]);
  }
});

test("unwrapPlaza preserves explicitly empty public groups", () => {
  const empty = { groups: [] };
  for (const response of [empty, { data: empty }, { code: 0, data: empty }]) {
    assert.equal(unwrapPlaza(response).groups, empty.groups);
  }
});

test("unwrapPlaza rejects malformed catalogs and error envelopes even with groups", () => {
  for (const response of [
    null, undefined, "bad", {}, { data: {} }, { groups: {} },
    { code: 0, data: { groups: null } }, { data: null, groups: [] },
    { code: 403, data: { groups: [] } }, { code: 500, data: catalog },
    { code: "0", data: { groups: [] } },
  ]) {
    assert.equal(unwrapPlaza(response), null);
  }
});

test("the adapter preserves rates, pricing, tiers and time rules consumed by the shared Main display", () => {
  const parsed = unwrapPlaza({ code: 0, data: catalog });
  assert.equal(parsed.groups[0].models[0], catalog.groups[0].models[0]);
  assert.deepEqual(buildPlazaRows(parsed.groups, "all"), buildPlazaRows(catalog.groups, "all"));
  assert.equal(buildPlazaRows(parsed.groups, "all")[0].primary.rate, 0.25);
});

test("public text normalization does not invent additional groups", () => {
  const parsed = unwrapPlaza({ groups: catalog.groups, description: 42, cn_prefixes: ["local", 3] });
  assert.equal(parsed.description, "");
  assert.deepEqual(parsed.cn_prefixes, ["local"]);
  assert.equal(parsed.groups.length, 1);
});
