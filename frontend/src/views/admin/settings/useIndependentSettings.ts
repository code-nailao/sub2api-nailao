import { onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { useAppStore } from "@/stores";
import { extractApiErrorMessage } from "@/utils/apiError";

// These cards have dedicated endpoints. A failed or pending GET never exposes
// an editable default or enables a PUT. Each retry affects just this card.
export function useIndependentSettings<T extends object>(options: {
  key: string;
  read: () => Promise<T>;
  write: (value: T) => Promise<T>;
  normalize?: (value: T) => T;
}) {
  const { t } = useI18n();
  const appStore = useAppStore();
  const loading = ref(false);
  const saving = ref(false);
  const form = ref<T>();

  function apply(value: T) {
    form.value = options.normalize ? options.normalize(value) : value;
  }

  async function load() {
    if (loading.value || form.value) return;
    loading.value = true;
    try {
      apply(await options.read());
    } catch {
      form.value = undefined;
    } finally {
      loading.value = false;
    }
  }

  async function save() {
    if (!form.value || saving.value || loading.value) return;
    saving.value = true;
    try {
      const updated = await options.write(JSON.parse(JSON.stringify(form.value)));
      apply(updated);
      appStore.showSuccess(t(`admin.settings.${options.key}.saved`));
    } catch (error) {
      appStore.showError(extractApiErrorMessage(error, t(`admin.settings.${options.key}.saveFailed`)));
    } finally {
      saving.value = false;
    }
  }

  onMounted(load);
  return { form, loading, saving, load, save };
}
