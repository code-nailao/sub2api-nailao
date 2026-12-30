import { authorizedJSON } from "./session.js";
import { groupMark } from "./creation-guide.js";

// Settings dialogs of the Portal page that hosts Image Studio and Canvas. They
// open above the client frame and call only this origin's /api/studio/ routes.
// Portal checks every value again; the checks here only save a round trip.

const MODEL_ID = /^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$/;
const API_LABEL = /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/;
const MAX_MODELS = 32;
const IMAGE_LIKE = /image|imagen|imagine|dall|flux|banana|seedream/i;
// Paths mirror the server contract and are never typed by the user.
const PROTOCOLS = [
  { value: "openai_images", label: "OpenAI 图片接口", prefix: "/v1" },
  { value: "grok_image", label: "Grok 图片接口", prefix: "/v1" },
  { value: "gemini_native", label: "Gemini 原生接口", prefix: "/v1beta" },
];
const GROUP_BLOCKERS = {
  group_inactive: "分组未启用",
  image_generation_disabled: "分组未开启图片生成",
  unsupported_platform: "平台暂不支持",
  group_missing: "分组已删除或停用",
};
const KEY_BLOCKERS = {
  no_group: "未绑定分组",
  media_engine_group: "请直接在分组列表中选择",
  model_hub_group: "请在画布分组列表中选择",
};

/** Candidates that look like image models first; the order is otherwise kept. */
export function sortCandidates(models) {
  const image = models.filter((id) => IMAGE_LIKE.test(id));
  return [...image, ...models.filter((id) => !IMAGE_LIKE.test(id))];
}

/** The managed entries to save, from the rows as the administrator left them. */
export function managedGroups(entries) {
  const groups = [];
  for (const { group, enabled, models, dirty, reset } of entries) {
    if (group.locked || reset) continue;
    const kept = group.source === "managed" || group.source === "override";
    if (!kept && !dirty) continue;
    const list = models.length ? models : group.file_models?.length ? group.file_models : group.models;
    if (!list.length) {
      if (enabled) return { error: `请为「${group.name || "#" + group.group_id}」至少选择一个模型。` };
      continue;
    }
    // A file entry put back exactly as the file has it needs no managed copy.
    if (!kept && group.source === "file" && enabled && list.join("\n") === group.models.join("\n")) continue;
    groups.push({ group_id: group.group_id, models: list, enabled });
  }
  return { groups };
}

/** Mirror the server's derived path for the read-only preview. */
export function customPathPrefix(platform, protocol) {
  if (platform === "antigravity") return protocol === "gemini_native" ? "/antigravity/v1beta" : null;
  return PROTOCOLS.find((item) => item.value === protocol)?.prefix || null;
}

export function customAddressChoice(labels, defaultLabel, savedLabel) {
  return { label: labels.includes(savedLabel) ? savedLabel : defaultLabel,
    removed: Boolean(savedLabel && !labels.includes(savedLabel)) };
}

export function customPreview(origin, platform, protocol) {
  const prefix = customPathPrefix(platform, protocol);
  if (!prefix) return "请选择接口类型。";
  const paths = protocol === "gemini_native" ? `${origin}${prefix}/models/<模型>:generateContent`
    : `${origin}${prefix}/images/generations（编辑：${origin}${prefix}/images/edits）`;
  return `路径由系统自动拼接，不需要填写：${paths}`;
}

export function customAPILabelRequest(labels, defaultLabel) {
  if (labels.length > 16 || labels.some((label) => !API_LABEL.test(label)) || new Set(labels).size !== labels.length ||
      (labels.length ? !labels.includes(defaultLabel) : defaultLabel !== "")) return { error: "API 子域名需为不重复的小写 DNS 标签，最多 16 个，并选择默认地址。" };
  return { custom_api_labels: labels, custom_api_default: defaultLabel };
}

/** The save request contains a selected address, never an editable path. */
export function customRequest({ keyId, protocol, apiLabel = "", platform = "", models }) {
  if (!Number.isSafeInteger(keyId) || keyId < 1) return { error: "请选择一把密钥。" };
  if (!customPathPrefix(platform, protocol)) return { error: "请选择接口类型。" };
  if (apiLabel && !API_LABEL.test(apiLabel)) return { error: "请选择 API 子域名。" };
  if (!models.length) return { error: "请至少选择一个模型。" };
  return { body: { key_id: keyId, protocol, api_label: platform === "antigravity" ? "" : apiLabel, models } };
}

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (value === undefined || value === null) continue;
    if (key === "class") node.className = value;
    else if (key === "text") node.textContent = value;
    else if (key.startsWith("on")) node.addEventListener(key.slice(2), value);
    else if (key.includes("-") || key === "role") node.setAttribute(key, value);
    else node[key] = value;
  }
  for (const child of children.flat()) if (child !== null && child !== undefined) node.append(child);
  return node;
}
const button = (text, onclick, className, label) => el("button", { type: "button", text, onclick, class: className, "aria-label": label });

let current = null;
function openDialog(title, hint) {
  current?.close();
  const body = el("div", { class: "portal-dialog-body" });
  const status = el("p", { class: "portal-dialog-status", role: "status", "aria-live": "polite" });
  const actions = el("div", { class: "portal-dialog-actions" });
  const node = el("dialog", { class: "portal-dialog", "aria-label": title },
    el("h2", { text: title }), el("p", { class: "portal-dialog-hint", text: hint }), body, status, actions);
  // The close event arrives later, and in a background tab much later, so a
  // dialog closed from here is removed at once; the event covers the Escape key.
  const cleanup = () => {
    if (view.closed) return;
    view.closed = true;
    node.remove();
    window.removeEventListener("sources:locked", view.close);
    if (current === view) current = null;
  };
  const view = { node, body, status, actions, closed: false, close: () => { if (node.open) node.close(); cleanup(); } };
  node.addEventListener("close", cleanup);
  // Signing out or switching account in another tab closes an open dialog.
  window.addEventListener("sources:locked", view.close);
  document.body.append(node);
  node.showModal();
  current = view;
  return view;
}
function say(view, text, kind = "") {
  view.status.textContent = text;
  view.status.dataset.kind = kind;
}
async function busy(view, text, task) {
  if (view.closed) return;
  const controls = [...view.node.querySelectorAll("button,input,select,textarea")].filter((control) => !control.disabled);
  for (const control of controls) control.disabled = true;
  say(view, text);
  try {
    await task();
  } catch (error) {
    if (!view.closed) say(view, error.message || "操作未完成，请重试。", "error");
  } finally {
    for (const control of controls) control.disabled = false;
  }
}
async function request(path, options, messages = {}) {
  const result = await authorizedJSON(path, options);
  if (result.ok) return result.data;
  throw Error(messages[result.data?.error] || (result.status === 401 ? "登录已失效，请重新登录主站后再试。" : "暂时无法完成，请稍后重试。"));
}

// Models are fetched and then picked from the list. Typing a name is the
// fallback for a list that cannot be fetched or lacks a model.
function modelPicker({ selected, load, onChange = () => {}, preselect = false }) {
  let models = [...selected], candidates = [], filter = "", sequence = 0, loaded = false;
  const count = el("span", { class: "portal-note" });
  const note = el("p", { class: "portal-note", role: "status" });
  const search = el("input", { type: "text", placeholder: "搜索模型...", autocomplete: "off", spellcheck: false, hidden: true, "aria-label": "搜索模型" });
  const list = el("div", { class: "portal-candidates" });
  const custom = el("input", { type: "text", placeholder: "输入自定义模型名称", autocomplete: "off", spellcheck: false, "aria-label": "自定义模型名称" });
  const say = (text, kind = "") => { note.textContent = text; note.dataset.kind = kind; };
  const change = (next) => { models = next; onChange(); render(); };
  const add = (id) => {
    if (models.includes(id)) { say("该模型已存在。"); return; }
    if (!MODEL_ID.test(id)) { say(`模型名称「${id}」含有不支持的字符。`, "error"); return; }
    if (models.length >= MAX_MODELS) { say(`最多选择 ${MAX_MODELS} 个模型。`, "error"); return; }
    change([...models, id]);
  };
  const addTyped = () => {
    const id = custom.value.trim();
    if (!id) return;
    custom.value = "";
    add(id);
  };
  const manual = el("details", { class: "portal-manual" }, el("summary", { text: "获取不到？手动填写模型名称" }),
    el("div", { class: "portal-model-add" }, custom, button("填入", addTyped)));
  const refreshButton = button("获取模型", () => void refresh());
  const clearButton = button("清除所有模型", () => change([]), "portal-link");
  function render() {
    // A picked model the list does not have (typed, or saved earlier) stays visible in front.
    const all = [...models.filter((id) => !candidates.includes(id)), ...candidates];
    const shown = filter ? all.filter((id) => id.toLowerCase().includes(filter)) : all;
    list.replaceChildren(...shown.map((id) => el("button", { type: "button", class: "portal-candidate", "aria-pressed": String(models.includes(id)), text: id,
      onclick: () => models.includes(id) ? change(models.filter((model) => model !== id)) : add(id) })));
    if (!shown.length) list.append(el("span", { class: "portal-empty", text: all.length ? "没有匹配的模型" : loaded ? "没有可选的模型" : "尚未获取模型" }));
    search.hidden = all.length <= 12;
    count.textContent = `已选择 ${models.length} 个模型`;
    clearButton.hidden = !models.length;
    refreshButton.textContent = loaded ? "重新获取" : "获取模型";
  }
  async function refresh() {
    const current = ++sequence;
    refreshButton.disabled = true;
    say("正在获取模型…");
    try {
      const ids = sortCandidates(await load());
      if (current !== sequence) return;
      candidates = ids;
      loaded = true;
      let picked = 0;
      if (preselect && !models.length) {
        // A starting point from the names only; the user confirms or changes it.
        const image = ids.filter((id) => IMAGE_LIKE.test(id)).slice(0, MAX_MODELS);
        picked = image.length;
        if (picked) { models = image; onChange(); }
      }
      if (!ids.length) {
        manual.open = true;
        say("没有获取到模型，可以在下方手动填写模型名称。", "error");
      } else say(picked ? `获取到 ${ids.length} 个模型，已按名称预选 ${picked} 个图片模型，可以调整。` : `获取到 ${ids.length} 个模型，点选要使用的。`);
    } catch (error) {
      if (current !== sequence) return;
      // A value the user has to correct first is not a failed fetch; the
      // field that holds it says what is wrong.
      if (error.fixInput) say("");
      else {
        manual.open = true;
        say(`${error.message || "获取模型失败。"}可以在下方手动填写模型名称。`, "error");
      }
    } finally {
      if (current === sequence) {
        refreshButton.disabled = false;
        render();
      }
    }
  }
  search.addEventListener("input", () => { filter = search.value.trim().toLowerCase(); render(); });
  custom.addEventListener("keydown", (event) => {
    if (event.key !== "Enter") return;
    event.preventDefault();
    addTyped();
  });
  render();
  return {
    node: el("div", { class: "portal-models" }, el("div", { class: "portal-models-head" }, count, refreshButton, clearButton), search, list, note, manual),
    get value() { return [...models]; },
    get loaded() { return loaded; },
    set(next) { models = [...next]; render(); },
    // Another key or interface is another list: an answer still on its way is dropped.
    reset() { sequence++; models = []; candidates = []; loaded = false; filter = ""; search.value = ""; refreshButton.disabled = false; say(""); render(); },
    refresh,
  };
}

/** Administrator: which groups the workbench and the canvas offer. */
export function openGroupSettings({ onSaved = () => {}, isCurrent, mode, mediaType, surface } = {}) {
  if (mode === "display" || mode === "visibility") return openDisplaySettings(isCurrent, onSaved, { mediaType, surface, mode });
  if (mode === "video") return openVideoSettings(isCurrent, onSaved);
  const view = openDialog("工作台分组设置", "勾选的分组会出现在图片工作台和无限画布里，仍然只有对该分组有权限的用户能看到它。保存后立即生效，不需要重启。");
  const call = (path, options, messages) => request(path, { ...options, isCurrent }, messages);
  const messages = {
    source_changed_refresh_page: "其他管理员刚修改过设置，已载入最新内容，请重新调整后保存。",
    studio_group_is_server_managed: "媒体引擎分组只能在服务器的登记文件里调整。",
    invalid_studio_registry: "有分组、模型或 API 子域名不符合要求，请检查后重试。",
    persistence_uncertain_restart_required: "设置已写入但未确认落盘，请联系运维核对后重启 Portal。",
    admin_required: "只有管理员可以修改分组设置。",
  };
  const allowCustom = el("input", { type: "checkbox" });
  const list = el("ul", { class: "portal-rows" });
  let revision = 0, rows = [], addressRows = [];
  const addressList = el("div");
  const addressSource = el("p", { class: "portal-note" });
  const addressDeployment = el("p", { class: "portal-note" });
  let apiHost = "";
  function addAddress(label = "", isDefault = false) {
    if (addressRows.length >= 16) { say(view, "最多设置 16 个 API 子域名。", "error"); return; }
    const input = el("input", { type: "text", value: label, autocomplete: "off", spellcheck: false, "aria-label": "API 子域名" });
    const radio = el("input", { type: "radio", name: "custom-api-default", checked: isDefault });
    const entry = { input, radio };
    entry.node = el("div", { class: "portal-address" }, input, el("code", { text: "." + apiHost }),
      el("label", {}, radio, "默认"), button("移除", () => {
        addressRows = addressRows.filter((item) => item !== entry);
        entry.node.remove();
        if (!addressRows.some((item) => item.radio.checked) && addressRows.length) addressRows[0].radio.checked = true;
      }, "portal-link", "移除 API 子域名"));
    addressRows.push(entry);
    addressList.append(entry.node);
  }
  const save = () => {
    const { groups, error } = managedGroups(rows.map((row) => row.entry()));
    if (error) { say(view, error, "error"); return; }
    const addresses = customAPILabelRequest(addressRows.map((row) => row.input.value.trim()), addressRows.find((row) => row.radio.checked)?.input.value.trim() || "");
    if (addresses.error) { say(view, addresses.error, "error"); return; }
    void busy(view, "正在保存…", async () => {
      const result = await authorizedJSON("/api/studio/admin/registry", { method: "PUT", isCurrent, body: { revision, custom_disabled: !allowCustom.checked, groups, ...addresses } });
      if (result.ok) {
        show(result.data);
        say(view, "已保存，已经生效。");
        onSaved();
        return;
      }
      if (result.data?.error === "source_changed_refresh_page") show(await call("/api/studio/admin/registry", undefined, messages));
      throw Error(messages[result.data?.error] || "暂时无法保存，请稍后重试。");
    });
  };
  const saveButton = button("保存", save, "portal-primary");
  function row(group) {
    let dirty = false, reset = false;
    const touched = () => { dirty = true; reset = false; note.textContent = ""; };
    const check = el("input", { type: "checkbox", checked: group.enabled, disabled: group.locked });
    const picker = group.locked ? null : modelPicker({ selected: group.models, onChange: touched, preselect: true,
      load: async () => (await call(`/api/studio/admin/groups/${group.group_id}/models`, undefined, messages)).models });
    const note = el("span", { class: "portal-note" });
    const tags = [
      group.locked ? "媒体引擎 · 服务器登记，只读" : { file: "服务器登记", override: "已在此修改", managed: "已在此加入" }[group.source],
      ...group.blockers.map((blocker) => GROUP_BLOCKERS[blocker] || blocker),
    ].filter(Boolean);
    const editor = el("div", { class: "portal-row-models" },
      picker ? picker.node : el("p", { class: "portal-fixed-models", text: group.models.join("、") }));
    const sync = () => { editor.hidden = !check.checked && !group.locked; };
    check.addEventListener("change", () => {
      touched();
      sync();
      // Ticking a group fetches its models at once, so they are picked, not typed.
      if (check.checked && picker && !picker.loaded) void picker.refresh();
    });
    const undo = group.source === "override" || group.source === "managed" ? button(group.source === "override" ? "恢复服务器登记" : "移除", () => {
      reset = true;
      dirty = false;
      check.checked = group.source === "override";
      picker.set(group.source === "override" ? group.file_models || [] : []);
      note.textContent = "保存后生效";
      sync();
    }, "portal-link") : null;
    sync();
    return {
      node: el("li", { class: "portal-row" },
        el("label", { class: "portal-row-head" }, check,
          el("span", { class: "portal-row-name", text: group.name || `分组 #${group.group_id}` }),
          el("span", { class: "portal-row-meta", text: `${group.platform || "未知平台"} · #${group.group_id}` })),
        el("div", { class: "portal-tags" }, tags.map((text) => el("span", { class: "portal-tag", text })), undo, note),
        editor),
      entry: () => ({ group, enabled: check.checked, models: picker ? picker.value : [], dirty, reset }),
    };
  }
  function show(data) {
    revision = data.revision;
    apiHost = data.api_host;
    addressRows = [];
    addressList.replaceChildren();
    for (const label of data.custom_api_labels || []) addAddress(label, label === data.custom_api_default);
    addressSource.textContent = `当前生效来源：${{ online: "在线设置", deployment: "部署配置", none: "未设置，使用主站地址" }[data.custom_api_source]}`;
    const deployment = data.deployment_api_labels || [];
    addressDeployment.textContent = deployment.length ? `部署初始值：${deployment.map((label) => label + "." + apiHost + (label === data.deployment_api_default ? "（默认）" : "")).join("、")}` : "部署初始值：未设置";
    allowCustom.checked = data.custom_disabled !== true;
    rows = data.groups.filter(group => !group.model_hub).map(row);
    list.replaceChildren(...rows.map((item) => item.node));
    if (!rows.length) list.append(el("li", { class: "portal-empty",
      text: data.groups.some(group => group.model_hub) ? "聚合模型由主站上架，这里暂无可设置的生图分组。" : "主站还没有启用的分组。" }));
    saveButton.hidden = data.writable !== true;
    if (data.writable !== true) say(view, messages.persistence_uncertain_restart_required, "error");
  }
  view.body.append(el("label", { class: "portal-toggle" }, allowCustom, "允许用户用自己的 API 密钥连接（自定义连接）"),
    el("section", { class: "portal-api-settings" }, el("h3", { text: "自定义连接可选的 API 子域名" }), addressList,
      button("添加", () => addAddress("", addressRows.length === 0), "portal-link", "添加 API 子域名"), addressSource, addressDeployment,
      el("p", { class: "portal-note", text: "留空则使用部署配置的初始值；都没有时使用主站地址。" })), list);
  view.actions.append(button("关闭", view.close), saveButton);
  void busy(view, "正在读取分组…", async () => {
    const data = await call("/api/studio/admin/registry", undefined, messages);
    say(view, "");
    show(data);
  });
}

/** Any user: connect with one of their own API keys. */
export function openCustomSettings({ onSaved = () => {}, isCurrent } = {}) {
  const view = openDialog("自定义连接", "用你在本站已有的 API 密钥连接图片工作台和无限画布，费用照常从余额扣除。域名固定为本站，可以选择 API 子域名；路径由系统自动拼接。");
  const call = (path, options, messages) => request(path, { ...options, isCurrent }, messages);
  const messages = {
    invalid_custom_connection: "API 地址、接口或模型不符合要求，请检查后重试。",
    custom_connection_unavailable: "这把密钥暂时不能使用：可能已撤销、已过期、无权访问，或者属于需要从分组列表进入的分组。",
    custom_connection_disabled: "管理员已关闭自定义连接。",
  };
  view.actions.append(button("关闭", view.close));
  function show(data) {
    if (data.enabled !== true) { view.body.append(el("p", { text: messages.custom_connection_disabled })); return; }
    const keys = Array.isArray(data.keys) ? data.keys : [];
    if (!keys.some((key) => !key.blocker)) {
      if (keys.some(key => key.blocker === "model_hub_group")) {
        view.body.append(el("p", { text: "聚合模型密钥仅支持在无限画布的分组列表中选择。" }));
        return;
      }
      view.body.append(el("p", {}, "当前账号还没有可用的 API 密钥。请先到 ",
        el("a", { href: "/keys", target: "_top", text: "API 密钥" }), " 页面，在要使用的分组下创建一把。"));
      return;
    }
    const saved = data.binding && keys.some((key) => key.id === data.binding.key_id && !key.blocker) ? data.binding : null;
    const keySelect = el("select", { "aria-label": "API 密钥" }, keys.map((key) => el("option", { value: String(key.id), disabled: Boolean(key.blocker),
      text: [key.name || "未命名", key.group_name || `分组 #${key.group_id}`, key.hint ? `…${key.hint}` : "", key.blocker ? `（${KEY_BLOCKERS[key.blocker] || "不可用"}）` : ""].filter(Boolean).join(" · ") })));
    const protocolSelect = el("select", { "aria-label": "接口类型" }, PROTOCOLS.map((item) => el("option", { value: item.value, text: item.label })));
    const labelSelect = el("select", { "aria-label": "API 子域名" }, (data.api_labels || []).map((label) => el("option", { value: label, text: label })));
    const address = el("div", { class: "portal-address" });
    const preview = el("p", { class: "portal-note" });
    const notice = el("p", { class: "portal-note" });
    const antiHint = el("p", { class: "portal-note", text: "Antigravity 分组暂时只能使用主站地址。" });
    const selectedKey = () => keys.find((key) => String(key.id) === keySelect.value);
    const choice = customAddressChoice(data.api_labels || [], data.api_default || "", saved?.api_label);
    labelSelect.value = choice.label;
    // A connection saved before subdomains existed still uses the main address until it is saved again.
    const legacy = Boolean(saved && !saved.api_label && (data.api_labels || []).length);
    notice.textContent = choice.removed ? "之前选的地址已停用，已改用默认地址。" : legacy ? "现在的连接仍使用主站地址，保存后改用上面选择的地址。" : "";
    const picker = modelPicker({ selected: saved ? saved.models : [], preselect: true, load: async () => {
      return (await call("/api/studio/custom/models", { method: "POST", body: { key_id: Number(keySelect.value), protocol: protocolSelect.value } }, messages)).models;
    } });
    const describe = () => {
      const anti = selectedKey().platform === "antigravity";
      const selectable = !anti && (data.api_labels || []).length > 0;
      address.replaceChildren(...(selectable ? [el("code", { text: "https://" }), labelSelect, el("code", { text: "." + data.api_host })]
        : [el("code", { class: "portal-fixed", text: data.api_origin })]));
      antiHint.hidden = !anti;
      notice.hidden = anti || !notice.textContent;
      preview.textContent = customPreview(selectable ? `https://${labelSelect.value}.${data.api_host}` : data.api_origin, selectedKey().platform, protocolSelect.value);
    };
    const setProtocols = (value) => {
      const options = selectedKey().platform === "antigravity" ? PROTOCOLS.filter((item) => item.value === "gemini_native") : PROTOCOLS;
      protocolSelect.replaceChildren(...options.map((item) => el("option", { value: item.value, text: item.label })));
      protocolSelect.value = options.some((item) => item.value === value) ? value : selectedKey().protocol;
    };
    keySelect.value = String(saved ? saved.key_id : keys.find((key) => !key.blocker).id);
    setProtocols(saved ? saved.protocol : selectedKey().protocol);
    keySelect.addEventListener("change", () => {
      setProtocols(selectedKey().protocol);
      describe();
      picker.reset();
      void picker.refresh();
    });
    protocolSelect.addEventListener("change", () => {
      describe();
      picker.reset();
      void picker.refresh();
    });
    labelSelect.addEventListener("change", describe);
    describe();
    view.body.append(
      el("label", { class: "portal-field" }, "API 密钥", keySelect),
      el("label", { class: "portal-field" }, "接口类型", protocolSelect),
      el("div", { class: "portal-field" }, "请求地址",
        address, notice, antiHint, preview),
      el("div", { class: "portal-field" }, "模型", picker.node));
    const save = () => {
      const { body, error } = customRequest({ keyId: Number(keySelect.value), protocol: protocolSelect.value, apiLabel: labelSelect.value, platform: selectedKey().platform, models: picker.value });
      if (error) { say(view, error, "error"); return; }
      void busy(view, "正在保存…", async () => {
        await call("/api/studio/custom", { method: "PUT", body }, messages);
        view.close();
        onSaved(true, body.key_id);
      });
    };
    if (data.binding) view.actions.append(button("删除自定义连接", () => void busy(view, "正在删除…", async () => {
      await call("/api/studio/custom", { method: "DELETE" }, messages);
      view.close();
      onSaved(false);
    })));
    view.actions.append(button("保存并连接", save, "portal-primary"));
    // The list is fetched as soon as the dialog opens.
    void picker.refresh();
  }
  void busy(view, "正在读取你的密钥…", async () => {
    show(await call("/api/studio/custom", undefined, messages));
    say(view, "");
  });
}

// Only an explicit model selection enables a group for video. Image settings
// and custom API addresses belong to the separate image registry editor.
function openVideoSettings(isCurrent, onSaved) {
  const view = openDialog("视频分组设置", "选择分组支持的视频模型，取消全部模型即可隐藏该组。主站需开启「允许图片生成」才能提交视频。");
  const list = el("ul", { class: "portal-rows" });
  const messages = {
    invalid_studio_registry: "分组或模型已变化，请重新加载后再试。",
    source_changed_refresh_page: "其他管理员已修改设置。请核对当前选择，再重新加载。",
    persistence_uncertain_restart_required: "保存状态待核对，请重新加载查看当前设置。",
    admin_required: "只有管理员可以修改视频分组。",
  };
  const reload = button("重新加载", load);
  const save = button("保存更改", submit, "portal-primary");
  let revision, rows;
  function update() {
    save.disabled = rows.some(row => !row.group.video_eligible && row.models.size > 0) ||
      !rows.some(row => [...row.models].join() !== row.original.join());
  }
  function row(group, candidates) {
    const original = group.video_models || [];
    const models = new Set(original);
    const name = group.name || `分组 #${group.group_id}`;
    const controls = el("div", { class: "portal-candidates", role: "group", "aria-label": name });
    const note = el("span", { class: "portal-note" });
    const node = el("li", { class: "portal-row" },
      el("div", { class: "portal-row-head" }, el("strong", { class: "portal-row-name", text: name }), note), controls);
    function draw() {
      if (!group.video_eligible) {
        note.textContent = models.size ? "分组已不可用，请移除后再保存。" : "保存后移除";
        const toggle = button(models.size ? "移除" : "撤销移除", () => {
          if (models.size) models.clear();
          else original.forEach(id => models.add(id));
          draw();
          update();
        }, "portal-link");
        controls.replaceChildren(el("span", { class: "portal-note", text: original.join("、") }), toggle);
        return;
      }
      note.textContent = models.size ? `已选 ${models.size} 个模型` : "未启用";
    }
    if (group.video_eligible) for (const id of candidates) {
      const option = button(id, () => {
        if (models.has(id)) models.delete(id);
        else models.add(id);
        option.setAttribute("aria-pressed", String(models.has(id)));
        draw();
        update();
      }, "portal-candidate");
      option.setAttribute("aria-pressed", String(models.has(id)));
      controls.append(option);
    }
    draw();
    return { group, original, models, node };
  }
  async function load() {
    save.hidden = reload.hidden = view.body.inert = true;
    say(view, "正在读取视频分组…");
    try {
      const data = await request("/api/studio/admin/registry", { isCurrent }, messages);
      if (view.closed) return;
      revision = data.revision;
      rows = data.groups.filter(group => !group.model_hub && (group.video_eligible || group.video_models?.length))
        .map(group => row(group, data.video_candidates));
      list.replaceChildren(...rows.map(item => item.node));
      save.hidden = view.body.inert = data.writable !== true || !rows.length;
      const empty = data.groups.some(group => group.model_hub) ? "聚合模型由主站上架，这里暂无可设置的视频分组。" : "主站暂无支持视频接口的分组。";
      say(view, !rows.length ? empty : !data.writable ? messages.persistence_uncertain_restart_required : "");
      update();
    } catch (error) {
      say(view, error.message, "error");
      reload.hidden = false;
    }
  }
  async function submit() {
    if (save.disabled || view.closed) return;
    const groups = rows.filter(item => item.models.size)
      .map(({ group, models }) => ({ group_id: group.group_id, models: [...models] }));
    view.node.oncancel = event => event.preventDefault();
    await busy(view, "正在保存…", async () => {
      await request("/api/studio/admin/video-groups", { isCurrent, method: "PUT", body: { revision, groups } }, messages);
      if (view.closed) return;
      view.close();
      onSaved();
    });
    if (!view.closed) {
      reload.hidden = false;
      view.node.oncancel = null;
    }
  }
  view.body.append(list);
  view.actions.append(reload, button("取消", view.close), save);
  void load();
}

// Each list has its own draft. Search, switching tabs and changing the
// presentation order never add or remove a recommendation.
const uses = { image: "生图", video: "视频", audio: "音频", text: "文本" };
const hasImages = g => g.enabled && !g.blockers.length;
const hasVideos = g => g.video_eligible && g.video_models?.length;
const hasAudio = g => g.model_hub && g.audio_eligible && g.audio_models?.length;
const eligible = { image: hasImages, video: hasVideos, audio: hasAudio, text: g => !g.model_hub && g.text_eligible };

function textInScope(mode, ids, id) {
  if (mode === "include") return ids.has(id);
  if (mode === "exclude") return !ids.has(id);
  return true;
}

// Keep the draft independent of search results and recommendations. Switching
// between inclusion and exclusion changes the meaning of the same checked IDs.
function textVisibilityEditor(onChange) {
  let mode, initial, original, selected, rows = [], unavailable, visibleCount;
  const modes = el("div", { class: "rec-kinds", role: "group", "aria-label": "文本分组显示方式" });
  const summary = el("strong", { role: "status" });
  const hint = el("span");
  const search = el("input", { type: "search", placeholder: "搜索分组或厂商", "aria-label": "搜索文本分组或厂商",
    oninput: () => { list.scrollTop = 0; render(); } });
  const toggle = button("", () => batch(false), "display-link");
  const invert = button("反选", () => batch(true), "display-link");
  const list = el("ul", { class: "rec-list", "aria-label": "文本分组" });
  const empty = el("p", { class: "rec-empty", role: "status" });
  const node = el("section", { class: "rec-settings text-scope" }, modes,
    el("div", { class: "scope-summary" }, summary, hint),
    el("div", { class: "rec-tools" }, search, toggle, invert), list, empty);
  for (const [value, label] of [["all", "全部显示"], ["include", "只显示所选"], ["exclude", "隐藏所选"]]) {
    const tab = button(label, () => {
      mode = value;
      changed();
    }, "scope-mode");
    tab.dataset.mode = value;
    modes.append(tab);
  }
  const visible = id => textInScope(mode, selected, id);
  const matches = () => rows.filter(row => !row.node.hidden && row.eligible);
  function batch(reverse) {
    const current = matches();
    const all = current.every(row => selected.has(row.id));
    for (const { id } of current) {
      if (reverse ? selected.has(id) : all) selected.delete(id);
      else selected.add(id);
    }
    changed();
  }
  function changed() {
    render();
    onChange();
  }
  function build(group) {
    const id = group.group_id;
    const name = group.name || "分组 #" + id;
    const mark = groupMark(group);
    const description = eligible.text(group) ? group.display_description || group.description :
      unavailable ? "暂时无法核对，已保留原设置" : "当前不可用，可取消勾选移除";
    const check = el("input", { type: "checkbox", "aria-label": name, onchange: () => {
      if (check.checked) selected.add(id);
      else selected.delete(id);
      changed();
    } });
    const state = el("span", { class: "scope-state" });
    const item = el("li", {}, el("label", { class: "scope-row" }, check, mark,
      el("span", { class: "rec-copy" }, el("strong", { text: name }),
        description ? el("span", { class: "scope-description", text: description, title: description }) : null), state));
    return { node: item, id, check, state, eligible: eligible.text(group), text: [name, description, mark.title, group.platform].join(" ").toLowerCase() };
  }
  function render() {
    const query = search.value.trim().toLowerCase();
    const all = mode === "all";
    for (const tab of modes.children) {
      tab.setAttribute("aria-pressed", String(tab.dataset.mode === mode));
      tab.disabled = unavailable;
    }
    let total = 0;
    visibleCount = 0;
    for (const row of rows) {
      row.check.hidden = row.check.disabled = all;
      row.check.checked = !all && selected.has(row.id);
      row.node.hidden = (all && !row.eligible) || !row.text.includes(query);
      const show = row.eligible && visible(row.id);
      if (row.eligible) total++;
      if (show) visibleCount++;
      row.state.textContent = !row.eligible ? "不可用" : show ? "显示" : "隐藏";
      row.state.classList.toggle("is-shown", Boolean(show));
    }
    summary.textContent = unavailable ? "暂时无法核对文本分组" : "画布显示 " + visibleCount + " / " + total + " 组";
    summary.classList.toggle("scope-warning", !!total && !visibleCount);
    hint.textContent = unavailable ? "请稍后重新打开，原设置已保留。" :
      mode === "include" ? "新增分组默认隐藏，用户仍需主站权限。" : "新增分组默认显示，用户仍需主站权限。";
    const current = matches();
    toggle.hidden = invert.hidden = all || unavailable;
    toggle.disabled = invert.disabled = !current.length;
    toggle.textContent = current.length && current.every(row => selected.has(row.id)) ? "取消全选" : "全选";
    invert.textContent = query ? "反选结果" : "反选";
    toggle.title = invert.title = "仅操作当前列表中可用的分组";
    empty.hidden = rows.some(row => !row.node.hidden);
    empty.textContent = query ? "没有匹配的分组。" : "暂无可选的文本分组。";
  }
  return {
    node, visible,
    load(data) {
      unavailable = data.text_groups_unavailable === true;
      mode = initial = data.text_visibility?.mode || "all";
      original = new Set(data.text_visibility?.group_ids || []);
      selected = new Set(original);
      // Keep existing choices together when opening, then leave every row in
      // place while the administrator edits the list.
      rows = data.groups.filter(g => eligible.text(g) || original.has(g.group_id)).map(build)
        .sort((a, b) => Number(original.has(b.id)) - Number(original.has(a.id)));
      list.replaceChildren(...rows.map(row => row.node));
      search.value = "";
      render();
    },
    get hidesAll() { return mode === "include" && !selected.size || (!unavailable && mode !== "all" && !visibleCount); },
    changes() {
      if (mode === initial && (mode === "all" ||
        selected.size === original.size && [...selected].every(id => original.has(id)))) return;
      return { mode, group_ids: mode === "all" ? [] : [...selected] };
    },
  };
}

function recommendationEditor(mediaType, onChange, textVisible) {
  let kind = Object.hasOwn(uses, mediaType) ? mediaType : "image";
  let groups = [], textUnavailable = false, initial, chosen, entries = [];
  const tabs = el("div", { class: "rec-kinds", role: "group", "aria-label": "推荐用途" });
  const totals = {};
  const hint = el("p", { class: "rec-hint" });
  const search = el("input", { type: "search", placeholder: "搜索分组", "aria-label": "搜索推荐分组", oninput: filter });
  const only = el("input", { type: "checkbox", onchange: filter });
  const clear = button("", () => {
    chosen[kind].clear();
    draw();
    onChange();
  }, "display-link");
  const list = el("ul", { class: "rec-list" });
  const empty = el("p", { class: "rec-empty", role: "status" });
  const tools = el("div", { class: "rec-tools" }, search, el("label", {}, only, "只看推荐"), clear);
  const node = el("section", { class: "rec-settings" }, tabs, hint, tools, list, empty);
  for (const [type, label] of Object.entries(uses)) {
    totals[type] = el("span", { "aria-hidden": "true" });
    const tab = button(label, () => {
      if (kind === type) return;
      kind = type;
      search.value = "";
      only.checked = false;
      draw();
    }, "rec-kind", label);
    tab.dataset.kind = type;
    tab.append(totals[type]);
    tabs.append(tab);
  }
  function mark(row) {
    const active = chosen[kind].has(row.id);
    row.toggle.setAttribute("aria-pressed", String(active));
    row.toggle.textContent = row.available ? (active ? "已推荐" : "推荐") : (active ? "移除" : "撤销移除");
    row.toggle.setAttribute("aria-label", (row.available ? "推荐" : "移除失效推荐") + " " + row.name);
  }
  function filter() {
    const query = search.value.trim().toLowerCase();
    let visible = 0;
    for (const row of entries) {
      row.node.hidden = (only.checked && !chosen[kind].has(row.id)) || !row.text.includes(query);
      if (!row.node.hidden) visible++;
    }
    empty.hidden = visible > 0;
    empty.textContent = !entries.length ? "暂无可推荐的" + uses[kind] + "分组。" :
      query ? "没有匹配的分组。" : "当前没有推荐，取消「只看推荐」可查看全部分组。";
    if (kind === "text" && textUnavailable && !entries.length) empty.textContent = "暂时读不到文本模型，请稍后重新打开。";
    for (const type of Object.keys(uses)) totals[type].textContent = String(chosen[type].size);
    clear.disabled = !chosen[kind].size;
  }
  function build(group) {
    const id = group.group_id;
    const excluded = kind === "text" && group.text_eligible && !textVisible(id);
    const available = Boolean(eligible[kind](group)) && !excluded;
    const name = group.name || "分组 #" + id;
    const description = available ? group.display_description || group.description :
      excluded ? "已在画布隐藏，恢复显示后推荐生效" :
      kind === "text" && textUnavailable ? "暂时无法核对，已保留原推荐" : "当前不可用，用户看不到此推荐";
    const toggle = button("", () => {
      const ids = chosen[kind];
      if (ids.has(id)) ids.delete(id);
      else ids.add(id);
      mark(row);
      filter();
      onChange();
    }, "rec-toggle");
    const content = el("div", { class: "rec-copy" }, el("strong", { text: name }),
      description ? el("p", { text: description, title: description }) : null);
    const item = el("li", { class: "rec-row" + (available ? "" : " rec-unavailable") },
      groupMark(group), content, toggle);
    const row = { node: item, toggle, id, name, available, text: [name, description, group.model_hub ? "聚合模型" : group.platform].join(" ").toLowerCase() };
    mark(row);
    return row;
  }
  function draw() {
    for (const tab of tabs.children) {
      tab.setAttribute("aria-pressed", String(tab.dataset.kind === kind));
      tab.hidden = tab.dataset.kind === "audio" && kind !== "audio" && !initial.audio.size && !groups.some(hasAudio);
    }
    const imageHint = groups.some(g => g.model_hub && hasImages(g))
      ? "聚合模型仅在画布推荐，其余生图推荐与工作台共用。" : "工作台和画布共用生图推荐。";
    hint.textContent = (kind === "image" ? imageHint : uses[kind] + "推荐仅用于画布。") + "回访优先用原密钥。";
    clear.textContent = "清空" + uses[kind] + "推荐";
    entries = groups.filter(g => initial[kind].has(g.group_id) || chosen[kind].has(g.group_id) ||
      eligible[kind](g) && (kind !== "text" || textVisible(g.group_id))).map(build);
    list.replaceChildren(...entries.map(row => row.node));
    list.scrollTop = 0;
    filter();
  }
  return {
    node,
    refreshText() { if (kind === "text") draw(); },
    load(data) {
      groups = data.groups;
      textUnavailable = data.text_groups_unavailable === true;
      initial = {};
      chosen = {};
      for (const type of Object.keys(uses)) {
        initial[type] = new Set(data.recommendations?.[type] || []);
        chosen[type] = new Set(initial[type]);
      }
      search.value = "";
      only.checked = false;
      draw();
    },
    changes() {
      const edits = {};
      for (const type of Object.keys(uses)) {
        const ids = chosen[type];
        if (ids.size !== initial[type].size || [...ids].some(id => !initial[type].has(id))) edits[type] = [...ids];
      }
      return Object.keys(edits).length ? edits : undefined;
    },
  };
}

// Editing presentation never submits the registry's enabled flags, model
// lists or endpoint settings. A locked engine can still have display text.
function openDisplaySettings(isCurrent, onSaved, { mediaType, surface, mode: start }) {
  const view = openDialog("创作分组设置", "仅在创作工具生效，主站分组和推荐名单保持不变。");
  view.node.classList.add("display-settings");
  let savedScope, savedIDs;
  const scope = surface === "canvas" ? textVisibilityEditor(() => {
    recommendations.refreshText();
    update();
  }) : null;
  const recommendations = recommendationEditor(mediaType, update, id =>
    scope ? scope.visible(id) : textInScope(savedScope, savedIDs, id));
  const list = el("ol", { class: "display-list" });
  const mode = el("span");
  const reset = button("恢复自动排序", () => {
    rows = [...original];
    manual = false;
    draw();
  }, "display-link");
  const sorting = el("section", { class: "display-sorting", hidden: true },
    el("div", { class: "display-toolbar" }, mode, reset),
    el("p", { class: "rec-hint", text: "图片、视频和音频共用排序与描述，描述留空时沿用主站原文。" }), list);
  const pages = el("div", { role: "group", "aria-label": "展示设置", class: "display-pages" });
  const panels = new Map();
  function addPage(label, panel) {
    const tab = button(label, () => switchPage(panel), "display-tab");
    pages.append(tab);
    panels.set(panel, tab);
  }
  function switchPage(current) {
    for (const [panel, tab] of panels) {
      panel.hidden = panel !== current;
      tab.setAttribute("aria-pressed", String(!panel.hidden));
    }
    view.body.scrollTop = 0;
  }
  addPage("推荐分组", recommendations.node);
  if (scope) addPage("文本可见范围", scope.node);
  addPage("排序与描述", sorting);
  const save = button("保存更改", submit, "portal-primary");
  const reload = button("重新加载", load);
  const cancel = button("取消", view.close);
  const messages = {
    invalid_studio_registry: "分组信息已变化，请重新加载后再试。",
    studio_registry_unavailable: "暂时读不到主站分组，请稍后重试。",
    persistence_uncertain_restart_required: "保存结果待核对，请重新加载查看当前设置。",
    source_changed_refresh_page: "其他管理员已更新设置。当前修改尚未保存，请核对后重新加载。",
    canvas_text_catalog_unavailable: "暂时无法核对文本模型，请稍后再保存。",
    admin_required: "只有管理员可以编辑分组展示。",
    invalid_json: "保存失败，请检查描述长度和内容。",
  };
  let revision, rows = [], original = [], initialOrder, manual, dragged;
  const order = () => manual ? rows.map(row => row.group.group_id) : [];
  function changes() {
    const body = { revision };
    const edits = recommendations.changes();
    if (edits) body.recommendations = edits;
    const visibility = scope?.changes();
    if (visibility) body.text_visibility = visibility;
    if (order().join() !== initialOrder) body.order = order();
    const descriptions = [];
    for (const { group, input } of rows) {
      const text = input.value.trim();
      if (text !== (group.display_description || "")) descriptions.push({ group_id: group.group_id, text });
    }
    if (descriptions.length) body.descriptions = descriptions;
    return body;
  }
  function update() {
    const body = changes();
    reset.disabled = !manual;
    save.disabled = !body.recommendations && !body.text_visibility && !body.order && !body.descriptions;
    save.textContent = body.text_visibility && scope.hidesAll ? "保存并隐藏全部文本分组" : "保存更改";
    for (const row of rows) row.restore.hidden = !row.input.value.trim();
  }
  function draw() {
    mode.textContent = manual ? "手动排序 · 用户仍会选中上次的密钥" : "自动排序 · 优先显示已有密钥和推荐分组";
    for (const [index, row] of rows.entries()) {
      row.up.disabled = index === 0;
      row.down.disabled = index === rows.length - 1;
      row.index.textContent = String(index + 1);
    }
    list.replaceChildren(...rows.map(row => row.node));
    update();
  }
  function move(row, target) {
    const from = rows.indexOf(row);
    if (from < 0 || target < 0 || target >= rows.length || from === target) return;
    rows.splice(from, 1);
    rows.splice(target, 0, row);
    manual = true;
    draw();
    const direction = target < from ? row.up : row.down;
    (direction.disabled ? (target === 0 ? row.down : row.up) : direction).focus({ preventScroll: true });
    row.node.scrollIntoView({ block: "nearest" });
  }
  function buildRow(group) {
    const name = group.name;
    const index = el("span", { class: "display-number", "aria-hidden": "true" });
    const handle = el("span", { class: "display-grip", draggable: true, title: "拖动排序", "aria-hidden": "true" }, index);
    const input = el("textarea", { rows: 2, value: group.display_description || "",
      "aria-label": name + "的创作区描述", placeholder: group.description || "主站暂无描述，可填写适用场景或使用建议", oninput: update });
    const restore = button("沿用主站", () => { input.value = ""; update(); input.focus(); },
      "display-link", name + "沿用主站描述");
    const source = el("details", { class: "display-source" },
      el("summary", { text: "主站原文" }), el("p", { text: group.description || "未填写" }));
    const up = button("↑", () => move(row, rows.indexOf(row) - 1), "display-move", "上移 " + name);
    const down = button("↓", () => move(row, rows.indexOf(row) + 1), "display-move", "下移 " + name);
    const media = ["image", "video", "audio"].filter(kind => eligible[kind](group));
    const caption = media.length === 1 && media[0] === "image" ? "" :
      " · " + (media.length === 1 ? "仅" : "") + media.map(kind => uses[kind]).join("、");
    const node = el("li", { class: "display-row" }, handle,
      el("div", { class: "display-edit" },
        el("div", { class: "display-row-heading" }, el("div", {}, el("strong", { text: name }),
          caption ? el("span", { class: "portal-note", text: caption }) : null), restore),
        input, source),
      el("div", { class: "display-moves" }, up, down));
    const row = { group, node, index, input, restore, up, down };
    handle.ondragstart = event => {
      dragged = row;
      event.dataTransfer.setData("text/plain", name);
      event.dataTransfer.effectAllowed = "move";
    };
    handle.ondragend = clearDrag;
    node.ondragover = event => {
      if (!dragged || dragged === row) return;
      event.preventDefault();
      node.classList.add("display-target");
    };
    node.ondragleave = event => {
      if (!node.contains(event.relatedTarget)) node.classList.remove("display-target");
    };
    node.ondrop = event => {
      if (!dragged) return;
      event.preventDefault();
      move(dragged, rows.indexOf(row));
      clearDrag();
    };
    return row;
  }
  function clearDrag() {
    dragged = null;
    for (const row of rows) row.node.classList.remove("display-target");
  }
  function load() {
    reload.hidden = true;
    save.hidden = true;
    view.body.inert = true;
    say(view, "正在读取分组…");
    void request("/api/studio/admin/registry?display=1", { isCurrent }, messages).then(data => {
      if (view.closed) return;
      const positions = new Map((data.display_order || []).map((id, i) => [id, i]));
      revision = data.revision;
      savedScope = data.text_visibility?.mode || "all";
      savedIDs = new Set(data.text_visibility?.group_ids || []);
      scope?.load(data);
      recommendations.load(data);
      original = data.groups.filter(g => hasImages(g) || hasVideos(g) || hasAudio(g)).map(buildRow);
      rows = [...original];
      manual = positions.size > 0;
      if (manual) rows.sort((a, b) => (positions.get(a.group.group_id) ?? Infinity) - (positions.get(b.group.group_id) ?? Infinity));
      initialOrder = order().join();
      draw();
      if (!rows.length) list.append(el("li", { class: "rec-empty", text: "暂无可排序的创作分组。" }));
      const writable = data.writable === true;
      view.body.inert = !writable;
      save.hidden = !writable;
      say(view, !writable ? messages.persistence_uncertain_restart_required : "");
    }).catch(error => {
      if (view.closed) return;
      say(view, error.message, "error");
      reload.hidden = false;
    });
  }
  async function submit() {
    if (save.disabled || view.closed) return;
    const body = changes();
    view.body.inert = save.disabled = cancel.disabled = true;
    view.node.oncancel = event => event.preventDefault();
    say(view, "正在保存…");
    try {
      await request("/api/studio/admin/display", { isCurrent, method: "PUT", body }, messages);
      if (view.closed) return;
      view.close();
      onSaved();
    } catch (error) {
      if (view.closed) return;
      view.body.inert = cancel.disabled = false;
      view.node.oncancel = null;
      reload.hidden = false;
      update();
      say(view, error.message, "error");
    }
  }
  view.body.append(pages, ...panels.keys());
  switchPage(start === "visibility" && scope ? scope.node : recommendations.node);
  view.actions.append(reload, cancel, save);
  load();
}
