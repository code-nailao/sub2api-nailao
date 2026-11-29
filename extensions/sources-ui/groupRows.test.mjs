import assert from "node:assert/strict";
import { test } from "node:test";
import { fitGroupRows } from "./groupRows.ts";

const groups = (count, width = 70) => Array.from({ length: count }, (_, index) => ({ id: index + 1, width }));
const layout = (overrides = {}) => fitGroupRows({
  width: 300,
  gap: 8,
  leadingWidth: 60,
  groups: groups(10),
  selectedId: "all",
  moreWidth: () => 90,
  ...overrides,
});

test("shows more than six groups when the complete list fits two rows without a control", () => {
  assert.deepEqual(layout({
    width: 400,
    groups: groups(8),
    moreWidth: () => { throw new Error("a fitting list must not reserve a more button"); },
  }), { visibleIds: [1, 2, 3, 4, 5, 6, 7, 8], hiddenCount: 0, canCollapse: false });
});

test("keeps the more button within two rows when the complete list overflows", () => {
  assert.deepEqual(layout(), { visibleIds: [1, 2, 3, 4, 5], hiddenCount: 5, canCollapse: true });
});

test("measures the control for each candidate's actual hidden count", () => {
  const counts = [];
  const result = layout({
    width: 200,
    gap: 5,
    leadingWidth: 40,
    groups: groups(12, 40),
    moreWidth: (hiddenCount) => {
      counts.push(hiddenCount);
      return hiddenCount >= 6 ? 80 : 45;
    },
  });
  assert.deepEqual(result, { visibleIds: [1, 2, 3, 4, 5], hiddenCount: 7, canCollapse: true });
  assert.ok(counts.includes(5));
  assert.ok(counts.includes(6));
  assert.ok(counts.includes(7));
});

test("a wider container removes the need to collapse", () => {
  assert.equal(layout().canCollapse, true);
  assert.deepEqual(layout({ width: 600 }), {
    visibleIds: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10], hiddenCount: 0, canCollapse: false,
  });
});

test("a selected later group is prepended and consumes space before fitting the prefix", () => {
  assert.deepEqual(layout({ selectedId: 9 }), {
    visibleIds: [9, 1, 2, 3, 4], hiddenCount: 5, canCollapse: true,
  });
  assert.deepEqual(layout({ selectedId: 2 }).visibleIds, [1, 2, 3, 4, 5]);
});

test("an absent selected group is not inserted", () => {
  assert.deepEqual(layout({ selectedId: 999 }), layout());
});

test("does not report a collapse when prepending the selection happens to fit every group", () => {
  assert.deepEqual(layout({
    width: 100,
    gap: 0,
    leadingWidth: 30,
    groups: [{ id: 1, width: 60 }, { id: 2, width: 40 }, { id: 3, width: 70 }],
    selectedId: 3,
    moreWidth: () => 20,
  }), { visibleIds: [3, 1], hiddenCount: 1, canCollapse: true });
});

test("keeps the selected group even when leading, selection and control require three rows", () => {
  assert.deepEqual(layout({
    width: 40, leadingWidth: 100, groups: groups(3, 100), selectedId: 3,
  }), { visibleIds: [3], hiddenCount: 2, canCollapse: true });
});

test("places the control before long groups when a narrow layout otherwise shows none", () => {
  assert.deepEqual(layout({
    width: 269.9,
    gap: 6,
    leadingWidth: 76,
    groups: [{ id: 1, width: 207 }, { id: 2, width: 256 }, { id: 3, width: 220 }],
    moreWidth: () => 116,
  }), { visibleIds: [1], hiddenCount: 2, canCollapse: true, controlBeforeGroups: true });
});

test("places the control first to keep a selected long group within two rows", () => {
  assert.deepEqual(layout({
    width: 269.9,
    gap: 6,
    leadingWidth: 76,
    groups: [{ id: 1, width: 207 }, { id: 2, width: 256 }, { id: 3, width: 220 }],
    selectedId: 2,
    moreWidth: () => 116,
  }), { visibleIds: [2], hiddenCount: 2, canCollapse: true, controlBeforeGroups: true });
});

test("keeps the normal trailing control when it already preserves a group", () => {
  assert.deepEqual(layout({
    width: 269.9,
    gap: 6,
    leadingWidth: 76,
    groups: [{ id: 1, width: 100 }, { id: 2, width: 256 }, { id: 3, width: 220 }],
    moreWidth: () => 116,
  }), { visibleIds: [1], hiddenCount: 2, canCollapse: true });
});

test("clamps individual item widths to the container", () => {
  assert.deepEqual(layout({ width: 40, leadingWidth: 100, groups: groups(1, 100) }), {
    visibleIds: [1], hiddenCount: 0, canCollapse: false,
  });
});

test("empty lists and unmeasured containers remain fully visible", () => {
  assert.deepEqual(layout({ groups: [] }), { visibleIds: [], hiddenCount: 0, canCollapse: false });
  for (const width of [0, -1]) {
    assert.deepEqual(layout({ width, groups: groups(3) }), {
      visibleIds: [1, 2, 3], hiddenCount: 0, canCollapse: false,
    });
  }
});

test("fractional widths wrap at the real container boundary", () => {
  assert.deepEqual(layout({ width: 100, gap: 0, leadingWidth: 50, groups: groups(1, 50), maxRows: 1 }), {
    visibleIds: [1], hiddenCount: 0, canCollapse: false,
  });
  const fractional = layout({ width: 100, gap: 0, leadingWidth: 50.1875,
    groups: groups(2, 50.1875), moreWidth: () => 10 });
  assert.equal(fractional.canCollapse, true);
  assert.equal(fractional.hiddenCount, 1);
});

test("honors a requested row limit", () => {
  assert.deepEqual(layout({ maxRows: 1 }), {
    visibleIds: [1], hiddenCount: 9, canCollapse: true,
  });
});
