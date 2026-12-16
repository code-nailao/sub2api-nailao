import { inject, onScopeDispose, provide, reactive, toRefs, watch, type InjectionKey } from "vue";
import type { SystemSettings, UpdateSettingsRequest } from "@/api/admin/settings";
import { useSettingsPage, type SettingsPanel } from "./useSettingsPage";

type Field = keyof UpdateSettingsRequest;
type ReadField = keyof SystemSettings;
type Accept = (key: Field | ReadField) => boolean;

interface Section {
  form: object;
  load?: (settings: SystemSettings, accept: Accept) => void;
  validate?: (edited: ReadonlySet<Field>) => boolean;
  payload: () => UpdateSettingsRequest;
  // Only add dependencies required by the API for the changed controls.
  include?: (key: Field, changed: ReadonlySet<Field>, loaded: boolean) => boolean;
  editable?: (key: Field) => boolean;
  hasDraft?: (key: Field) => boolean;
}

const sectionKey: InjectionKey<(section: Section) => void> = Symbol("settingsSection");
const fields = (values: UpdateSettingsRequest) => Object.keys(values) as Field[];

// Compare normalized request values so presentation defaults, format changes
// and missing optional fields stay out of unrelated writes.
function bind(part: Section, initial: SystemSettings) {
  const baseline = new Map<Field, string | undefined>();
  const formKeys = Object.keys(part.form) as ReadField[];
  const loaded = new Set<Field>();

  function load(data: SystemSettings, accept: Accept) {
    for (const key of formKeys) {
      if (!accept(key)) continue;
      const value = data[key];
      if (value != null) {
        Reflect.set(part.form, key, typeof value === "object" ? structuredClone(value) : value);
      }
    }
    part.load?.(data, accept);
    const values = part.payload();
    for (const key of fields(values)) {
      if (!accept(key)) continue;
      baseline.set(key, JSON.stringify(values[key]));
      if (data[key as ReadField] != null) loaded.add(key);
      else loaded.delete(key);
    }
  }

  function dirty(key: Field, values: UpdateSettingsRequest) {
    return JSON.stringify(values[key]) !== baseline.get(key);
  }

  function prepare(): UpdateSettingsRequest | null {
    // Validation can normalize a URL, table options or a document list.
    // Do not let that normalize an unrelated field into an unintended edit.
    const draft = part.payload();
    const edited = new Set(fields(draft).filter((key) =>
      part.editable?.(key) !== false && (dirty(key, draft) || part.hasDraft?.(key)),
    ));
    if (!edited.size) return {};
    if (part.validate && !part.validate(edited)) return null;

    const values = part.payload();
    const changed = new Set([...edited].filter((key) => values[key] !== undefined && dirty(key, values)));
    if (!changed.size) return {};
    return Object.fromEntries(fields(values)
      .filter((key) => values[key] !== undefined && part.editable?.(key) !== false)
      .filter((key) => changed.has(key) || part.include?.(key, changed, loaded.has(key)))
      .map((key) => [key, values[key]]));
  }

  function reconcile(data: SystemSettings, previous: SystemSettings, sent?: UpdateSettingsRequest) {
    const values = part.payload();
    const accepted = new Set<Field | ReadField>();
    for (const key of new Set([...formKeys, ...fields(values)])) {
      const field = key as Field;
      if (sent && Object.prototype.hasOwnProperty.call(sent, field)) {
        // Only acknowledge what this save actually submitted. A hidden SMTP
        // editor, for example, may still contain a pending password.
        if (JSON.stringify(values[field]) === JSON.stringify(sent[field])) accepted.add(key);
        else baseline.set(field, JSON.stringify(sent[field]));
        continue;
      }
      const readKey = key as ReadField;
      const incoming = JSON.stringify(data[readKey]);
      if (incoming === JSON.stringify(previous[readKey])) continue;
      // If another save already applied this edit, switching back to the old
      // value is now a real edit. Keep conflicting, still-local values intact.
      if (!dirty(field, values) || incoming === JSON.stringify(values[field])) {
        if (!part.hasDraft?.(field)) accepted.add(key);
      }
    }
    if (accepted.size) load(data, (key) => accepted.has(key));
  }

  load(initial, () => true);
  return { prepare, reconcile };
}

// Sections on the same tab share one PUT and one verification prompt. Independent
// cards with their own save button do not participate in this transaction.
export function useSettingsTab(section?: Section): SettingsPanel {
  const { snapshot, updateSettings } = useSettingsPage();
  const form = reactive<Record<string, unknown>>({});
  const sections = new Set<ReturnType<typeof bind>>();

  function register(part: Section) {
    if (!snapshot.value) throw new Error("Settings must be loaded before editing");
    const bound = bind(part, snapshot.value);
    Object.assign(form, toRefs(part.form));
    sections.add(bound);
    onScopeDispose(() => sections.delete(bound));
  }

  // KeepAlive retains editors even when they are not in the DOM. Merge the
  // server's new values into clean fields, including those on other tabs.
  let submitted: UpdateSettingsRequest | undefined;
  watch(snapshot, (data, previous) => {
    if (!data || !previous) return;
    for (const part of sections) part.reconcile(data, previous, submitted);
  }, { flush: "sync" });

  async function save() {
    const payload: UpdateSettingsRequest = {};
    for (const part of sections) {
      const changes = part.prepare();
      if (!changes) return false;
      Object.assign(payload, changes);
    }
    if (!Object.keys(payload).length) return true;

    // Freeze the values for the entire verification and retry cycle.
    const request: UpdateSettingsRequest = JSON.parse(JSON.stringify(payload));
    submitted = request;
    try {
      await updateSettings(request);
    } finally {
      submitted = undefined;
    }
    return true;
  }

  provide(sectionKey, register);
  if (section) register(section);
  return { form, save };
}

export function useSettingsSection(section: Section) {
  const register = inject(sectionKey);
  if (!register) throw new Error("Settings section outside its tab");
  register(section);
}
