import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readRecommendationSettings, resolveRecommendationScope } from './recommendationScope.ts';

test('settings normalize ids and label without imposing a selection', () => {
  assert.deepEqual(readRecommendationSettings({
    key_recommended_group_ids: [2, 2, -1, 1.5, '3', null], key_recommended_label: ' 自用推荐 ',
  }), { ids: [2], label: '自用推荐' });
  assert.deepEqual(readRecommendationSettings(null), { ids: [], label: '站长推荐' });
  assert.equal(readRecommendationSettings({ key_recommended_label: ' ' }, 'Recommended').label, 'Recommended');
});

test('all stays all with configured recommendations including delayed settings', () => {
  const groups = [{ id: 1 }, { id: 2 }, { id: 3 }];
  assert.equal(resolveRecommendationScope(groups, [], 'all').groups, groups);
  const result = resolveRecommendationScope(groups, [2], 'all');
  assert.equal(result.groups, groups);
  assert.equal(result.available, true);
});

test('recommended intersects authorized groups in their existing order', () => {
  const groups = [{ id: 3 }, { id: 1 }, { id: 2 }];
  assert.deepEqual(resolveRecommendationScope(groups, [2, 3, 999], 'recommended'), {
    available: true, groups: [{ id: 3 }, { id: 2 }],
  });
  assert.deepEqual(groups, [{ id: 3 }, { id: 1 }, { id: 2 }]);
});

test('no usable recommendations fall back to all; full recommendations keep the control', () => {
  const groups = [{ id: 1 }, { id: 2 }];
  for (const ids of [[], [999]]) {
    assert.deepEqual(resolveRecommendationScope(groups, ids, 'recommended'), { available: false, groups });
  }
  assert.deepEqual(resolveRecommendationScope(groups, [1, 2], 'recommended'), { available: true, groups });
});
