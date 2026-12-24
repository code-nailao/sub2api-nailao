import {
  computed,
  inject,
  onBeforeUnmount,
  provide,
  reactive,
  ref,
  shallowRef,
  type InjectionKey,
} from "vue";
import { useI18n } from "vue-i18n";
import { adminAPI } from "@/api";
import { provideSettingsReader, settingsReaderKey } from "@/features/sources/console/settingsRead";
import type { SystemSettings, UpdateSettingsRequest } from "@/api/admin/settings";
import type { AdminGroup } from "@/types";
import { useStepUp, isStepUpCancelled, isStepUpBlocked, stepUpBlockReason } from "@/composables/useStepUp";
import { useAppStore } from "@/stores";
import { useAdminSettingsStore } from "@/stores/adminSettings";
import { extractApiErrorMessage } from "@/utils/apiError";

export function useSettingsText() {
  const { t, locale } = useI18n();
  const isZhLocale = computed(() => locale.value.startsWith("zh"));
  const localText = (zh: string, en: string) => isZhLocale.value ? zh : en;
  return { t, locale, localText, isZhLocale };
}

export function isValidHttpUrl(url: string): boolean {
  if (!url) return true;
  try {
    const { protocol } = new URL(url);
    return protocol === "http:" || protocol === "https:";
  } catch {
    return false;
  }
}

const pageKey: InjectionKey<ReturnType<typeof createSettingsPage>> = Symbol("settingsPage");

export function useSettingsPage() {
  const page = inject(pageKey);
  if (!page) throw new Error("Settings panel outside SettingsView");
  return page;
}

export interface SettingsPanel {
  form: Record<string, unknown>;
  save: () => Promise<boolean>;
}

export function createSettingsPage() {
  const { t, localText } = useSettingsText();
  const appStore = useAppStore();
  const adminSettingsStore = useAdminSettingsStore();
  const settingsStepUp = useStepUp();
  const snapshot = shallowRef<SystemSettings>();
  // Only these two draft values drive controls on other tabs. The consuming
  // tabs never submit them.
  const shared = reactive({ api_base_url: "", email_verify_enabled: false });
  const loading = ref(true);
  const savingTab = ref("");
  const refreshRequired = ref(false);
  const groups = shallowRef<AdminGroup[]>([]);
  const groupsFailed = ref(false);
  const groupsLoading = ref(false);
  let groupsReady = false;

  const readSettings = inject(settingsReaderKey, undefined)
    ?? provideSettingsReader(() => adminAPI.settings.getSettings());

  async function loadSettings() {
    loading.value = true;
    try {
      const data = await readSettings();
      shared.api_base_url = data.api_base_url || "";
      shared.email_verify_enabled = !!data.email_verify_enabled;
      snapshot.value = data;
    } catch (error) {
      appStore.showError(extractApiErrorMessage(error, t("admin.settings.failedToLoad")));
    } finally {
      loading.value = false;
    }
  }

  async function loadGroups() {
    if (groupsReady || groupsLoading.value) return;
    groupsLoading.value = true;
    groupsFailed.value = false;
    try {
      groups.value = await adminAPI.groups.getAll();
      groupsReady = true;
    } catch {
      groupsFailed.value = true;
    } finally {
      groupsLoading.value = false;
    }
  }

  async function updateSettings(request: UpdateSettingsRequest) {
    let updated = await settingsStepUp.run(() => adminAPI.settings.updateSettings(request));
    if ("settings_committed" in updated && updated.settings_committed === true) {
      // The PUT committed. Only read back the current settings, never replay the write.
      try {
        updated = await adminAPI.settings.getSettings();
      } catch (error) {
        refreshRequired.value = true;
        throw error;
      }
    }
    const previous = snapshot.value;
    if (!previous) return;

    // Older PUT responses leave the TTFT mode empty. Keep the last known
    // choice, including a mode just saved, until a valid value is supplied.
    const next = { ...previous, ...updated };
    if (updated.openai_ttft_mode !== "semantic" && updated.openai_ttft_mode !== "visible") {
      next.openai_ttft_mode = request.openai_ttft_mode ?? previous.openai_ttft_mode;
    }
    if (shared.email_verify_enabled === previous.email_verify_enabled) {
      shared.email_verify_enabled = next.email_verify_enabled;
    }
    if (shared.api_base_url === previous.api_base_url) shared.api_base_url = next.api_base_url;
    snapshot.value = next;
  }

  async function savePanel(tab: string, panel: SettingsPanel) {
    if (refreshRequired.value || savingTab.value || !snapshot.value || !panel?.save) return;
    savingTab.value = tab;
    const before = snapshot.value;
    try {
      if (await panel.save()) appStore.showSuccess(t("admin.settings.settingsSaved"));
    } catch (error) {
      if (refreshRequired.value || isStepUpCancelled(error)) return;
      if (isStepUpBlocked(error)) {
        appStore.showError(stepUpBlockReason(error) === "STEP_UP_ADMIN_API_KEY_FORBIDDEN"
          ? t("stepUp.adminApiKeyForbidden") : t("stepUp.notEnabled"));
      } else if ((error as { reason?: string })?.reason === "STEP_UP_ENABLE_REQUIRES_TOTP") {
        appStore.showError(t("admin.settings.security.stepUpEnableRequiresTotp"));
      } else if ((error as { reason?: string })?.reason === "OIDC_SETTINGS_CHANGED") {
        appStore.showError(localText(
          "OIDC 登录已关闭，本次修改未保存。请确认当前设置后重试。",
          "OIDC sign-in is disabled. No changes were saved. Check the current settings before retrying.",
        ));
      } else {
        appStore.showError(extractApiErrorMessage(error, t("admin.settings.failedToSave")));
      }
    } finally {
      // A separate gateway request can fail after the main settings were saved.
      // Refresh only the caches that read fields owned by this tab.
      if (snapshot.value !== before) {
        if (tab === "appearance") {
          adminSettingsStore.setAdminSidebarOrderLocal(snapshot.value.admin_sidebar_order ?? {});
        }
        const refreshes: Promise<unknown>[] = [appStore.fetchPublicSettings(true)];
        if (tab === "appearance" || tab === "payment") refreshes.push(adminSettingsStore.fetch(true));
        await Promise.allSettled(refreshes);
      }
      savingTab.value = "";
    }
  }

  const page = {
    snapshot, shared, settingsStepUp, loading, savingTab, refreshRequired, loadSettings, savePanel, updateSettings,
    groups, groupsFailed, groupsLoading, loadGroups,
  };
  provide(pageKey, page);
  onBeforeUnmount(settingsStepUp.onCancel);
  return page;
}
