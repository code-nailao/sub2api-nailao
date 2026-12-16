import { useSettingsPage } from "../useSettingsPage";

export function useCallbackUrl() {
  const { shared } = useSettingsPage();
  return (path: string) => {
    const base = (shared.api_base_url || window.location.origin).replace(/\/+$/, "");
    const apiRoot = base.endsWith("/api/v1") ? base : `${base}/api/v1`;
    return `${apiRoot}${path}`;
  };
}
