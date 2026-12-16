import { computed, onBeforeUnmount, onMounted, ref, toRaw, watch } from "vue";
import { authorizedJSON } from "../../../internal/portal/web/session.js";
import type { HomeConfig } from "../types";

interface Draft {
  config: HomeConfig;
  main_origin: string;
  revision: number;
  versions: { id: number; published_at: string; published_by: number }[];
}

type Action = "draft" | "publish" | "restore";
const messages = {
  draft: "草稿已保存，公开首页未改变。",
  publish: "已发布，公开首页已更新。",
  restore: "历史版本已恢复为草稿，预览确认后发布。",
};

function imagePaths(config: HomeConfig) {
  return [
    config.logo_light,
    config.logo_dark,
    ...config.brand.contacts.flatMap(({ logo, qr_image }) => [logo, qr_image]),
  ];
}

export function useHomeEditor() {
  const config = ref<HomeConfig>();
  const saved = ref("");
  const dirty = computed(() => !!config.value && JSON.stringify(config.value) !== saved.value);
  const revision = ref(0);
  const versions = ref<Draft["versions"]>([]);
  const origin = ref("");
  const notice = ref("");
  const error = ref("");
  const conflict = ref(false);
  const pending = ref<Action | "load" | "upload" | "preview" | "">("");
  const busy = computed(() => !!pending.value);
  const preview = ref<HomeConfig>();
  const thumbnails = ref<Record<string, string>>({});
  const previewAssets = new Map<string, string>();
  const closed = ref(false);

  // Uploaded thumbnails and authenticated preview blobs have different lifetimes.
  function clearPreview() {
    for (const url of previewAssets.values()) URL.revokeObjectURL(url);
    previewAssets.clear();
    preview.value = undefined;
  }

  function releaseThumbnails(keep: string[] = []) {
    for (const [path, url] of Object.entries(thumbnails.value)) {
      if (keep.includes(path)) continue;
      URL.revokeObjectURL(url);
      delete thumbnails.value[path];
    }
  }
  watch(() => config.value ? imagePaths(config.value) : [], releaseThumbnails);

  function accept(data: Draft) {
    config.value = data.config;
    saved.value = JSON.stringify(data.config);
    revision.value = data.revision;
    versions.value = data.versions || [];
    origin.value = data.main_origin;
    conflict.value = false;
  }

  async function request(action?: Action, version?: number) {
    if (closed.value || busy.value) return;
    if (action && (!config.value || conflict.value)) return;
    if (action === "publish" && dirty.value) return;
    if (action === "draft" && !dirty.value) return;
    if ((!action || action === "restore") && dirty.value &&
        !window.confirm("此操作会替换未保存的修改，确定继续吗？")) return;

    pending.value = action || "load";
    notice.value = error.value = "";
    try {
      const result = action
        ? await authorizedJSON(`/api/home/${action}`, {
            method: "POST",
            body: {
              revision: revision.value,
              config: action === "draft" ? config.value : undefined,
              version,
            },
          })
        : await authorizedJSON("/api/home", { method: "GET" });
      if (closed.value) return;
      if (!result.ok) {
        if (result.status === 401) throw Error("登录已过期，请从主站重新打开。");
        if (result.status === 403) throw Error("此编辑器仅限管理员。");
        if (result.status === 409) {
          conflict.value = true;
          return;
        }
        throw Error("操作失败，请检查内容格式或稍后重试。");
      }
      if (!action || action === "restore") clearPreview();
      accept(result.data);
      if (action) notice.value = messages[action];
      return true;
    } catch (e) {
      if (!closed.value) error.value = (e as Error).message;
    } finally {
      pending.value = "";
    }
  }

  async function upload(file: File) {
    if (closed.value || busy.value || !config.value) return;
    pending.value = "upload";
    error.value = notice.value = "";
    try {
      if (file.size > 2 * 1024 * 1024 || !["image/png", "image/jpeg"].includes(file.type))
        throw Error("请选择 2MB 以内的 PNG / JPEG 图片");
      const result = await authorizedJSON("/api/home/assets", {
        method: "POST",
        rawBody: file,
        contentType: file.type,
      });
      if (closed.value) return;
      if (!result.ok) throw Error("图片格式错误或超过 2048 像素");
      const path: string = result.data.path;
      thumbnails.value[path] ??= URL.createObjectURL(file);
      return path;
    } catch (e) {
      if (!closed.value) error.value = (e as Error).message;
    } finally {
      pending.value = "";
    }
  }

  async function togglePreview() {
    if (closed.value || busy.value || !config.value) return;
    if (preview.value) {
      clearPreview();
      return;
    }
    pending.value = "preview";
    error.value = "";
    try {
      const value = structuredClone(toRaw(config.value));
      for (const path of new Set(imagePaths(value))) {
        if (!path.startsWith("/content-assets/")) continue;
        const result = await authorizedJSON("/api/home/assets/" + path.split("/").pop(), {
          responseType: "blob",
        });
        if (closed.value) return;
        if (!result.ok) throw Error("预览图片暂不可用");
        previewAssets.set(path, URL.createObjectURL(result.data));
      }
      const src = (path: string) => previewAssets.get(path) ?? path;
      value.logo_light = src(value.logo_light);
      value.logo_dark = src(value.logo_dark);
      for (const contact of value.brand.contacts) {
        contact.logo = src(contact.logo);
        contact.qr_image = src(contact.qr_image);
      }
      preview.value = value;
    } catch (e) {
      clearPreview();
      if (!closed.value) error.value = (e as Error).message;
    } finally {
      pending.value = "";
    }
  }

  function close() {
    closed.value = true;
    clearPreview();
    releaseThumbnails();
    config.value = undefined;
    versions.value = [];
    saved.value = notice.value = "";
    conflict.value = false;
  }
  function locked() {
    close();
    error.value = "主站已退出，请重新登录后打开。";
  }
  function beforeUnload(event: BeforeUnloadEvent) {
    if (!dirty.value) return;
    event.preventDefault();
    event.returnValue = "";
  }
  onMounted(() => {
    window.addEventListener("sources:locked", locked);
    window.addEventListener("beforeunload", beforeUnload);
    void request();
  });
  onBeforeUnmount(() => {
    close();
    window.removeEventListener("sources:locked", locked);
    window.removeEventListener("beforeunload", beforeUnload);
  });

  return {
    config, dirty, origin, revision, versions, pending, busy, conflict, error, notice,
    preview, togglePreview, request, upload, thumbnails, closed,
  };
}

export type UploadImage = ReturnType<typeof useHomeEditor>["upload"];
