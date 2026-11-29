# Shared display layout helpers

`groupRows.ts` fits the measured widths of group buttons within two rows. It shows the complete list when it fits, and reserves space for the expand control only when necessary. The selected group remains visible. `observeGroupRows.ts` observes an inert, complete measurement row and recalculates on container, content, and font changes; it never measures an already collapsed list.

Main model plaza and Portal homepage both consume these helpers. They have no Vue, API, database, pricing or permission dependencies. Each page owns its rendered controls and lifecycle cleanup. The measurement row must use the same dimensions and typography as those controls, be `aria-hidden` and `inert`, and must not use `display: none`.

Run the pure layout checks from the repository root:

```sh
node --test extensions/sources-ui/groupRows.test.mjs
```

Main component coverage is in `frontend/src/features/sources/model-plaza/__tests__/PlazaToolbar.spec.ts`. Real browser checks must include two rows without a toggle, overflow with an expand control, resizing in both directions, long selected groups, and narrow screens.
