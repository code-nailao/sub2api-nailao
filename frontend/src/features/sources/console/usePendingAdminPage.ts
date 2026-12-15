import { ref, watch } from 'vue'

// The existing router resolves compliance before an admin page is mounted.
// Don't start its data loaders underneath a mandatory dialog. This is not an
// authorization check: the router, server and global dialog still own access.
export function usePendingAdminPage(page: () => string | symbol | undefined, dialog: () => boolean) {
  const pending = ref(false)
  watch([page, dialog], ([current, blocking], [previous]) => {
    // A late server challenge must not discard edits on an already open page.
    if (!blocking || current !== previous) pending.value = !!current && blocking
  }, { immediate: true })
  return pending
}
