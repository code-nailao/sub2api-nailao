import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';

const source = await readFile(new URL('./internal/portal/web/creation-guide.js', import.meta.url), 'utf8');

export const CUSTOM_ID = 9000000000000001;
export const SETUP_ID = 9000000000000002;
export const MANAGE_ID = 9000000000000003;
export const initialGroups = [{ id: 26, name: 'Images' }, { id: 27, name: 'Grok' }];
export const boundKey = group => group === CUSTOM_ID ? 901 : group * 100 + 1;
export const guideKey = id => ({ id, name: `Fixture key ${id}`, hint: 'test' });

export function storageFixture(surface, { saved, remembered, otherSaved } = {}) {
  const values = new Map();
  if (saved) values.set(`sources:creation:9:${surface}`, JSON.stringify(saved));
  if (otherSaved) values.set(`sources:creation:9:${surface === 'studio' ? 'canvas' : 'studio'}`, JSON.stringify(otherSaved));
  if (remembered) values.set('sources:studio:last-group:9', remembered);
  const localStorage = {
    getItem: key => values.get(key) ?? null,
    setItem: (key, value) => values.set(key, value),
    removeItem: key => values.delete(key),
  };
  return { localStorage, values };
}

export function guideData(data) {
  return {
    ...data,
    groups: data.groups.map(group => ({
      description: `Fixture description for ${group.name}`,
      models: ['fixture-image-model'],
      keys: [guideKey(boundKey(group.id))],
      bound_key_id: boundKey(group.id),
      ...group,
    })),
    custom: data.custom?.configured
      ? { usable: true, key: guideKey(boundKey(CUSTOM_ID)), group_name: 'Custom image group', ...data.custom }
      : data.custom,
  };
}

export function fixtureConnectionId(groupId, keyId, restore = false) {
  return keyId && (restore || keyId !== boundKey(groupId)) ? `group-${groupId}-key-${keyId}` : `group-${groupId}`;
}

export function settingsFetch(recommended) {
  return async (path, { credentials }) => {
    assert.equal(path, '/api/v1/settings/public');
    assert.equal(credentials, 'omit');
    return { ok: true, json: async () => ({ data: { key_recommended_group_ids: recommended } }) };
  };
}

export function guideFixture(context) {
  let actions;
  const guide = {
    open: false,
    prepare() { this.open = this.pending = true; },
    cancel() { actions.cancel?.(); this.close(); },
    show(data, options, view) { Object.assign(this, { open: true, pending: false, data, options, view }); },
    close() { this.open = this.pending = false; },
    choose(body) {
      assert.ok(this.open, 'The picker must be open to confirm a connection');
      this.close();
      return actions.choose(body);
    },
    custom() { return actions.custom(); },
    manage() { return actions.manage(); },
    refresh(groupId) { return actions.refresh(groupId); },
  };
  const actualModule = new vm.SourceTextModule(source, { context });
  // Keep all production metadata and preference logic. Stub the DOM surface to
  // make the connection tests drive the same callbacks the picker buttons use.
  const module = new vm.SourceTextModule(`
    export { choices, recommendedGroups, rememberChoice, boundConnection, parseConnection, guideError } from './actual-creation-guide.js';
    import { fixtureGuide } from './fixture-guide.js';
    export const creationGuide = fixtureGuide;
  `, { context });
  const stub = new vm.SyntheticModule(['fixtureGuide'], function () {
    this.setExport('fixtureGuide', (_surface, callbacks) => {
      actions = callbacks;
      context.window.addEventListener('sources:locked', () => guide.close());
      return guide;
    });
  }, { context });
  return { guide, modules: {
    './creation-guide.js': module, './actual-creation-guide.js': actualModule, './fixture-guide.js': stub,
  } };
}
