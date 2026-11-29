# Shared display components and layout helpers

`groupRows.ts` fits the measured widths of group buttons within two rows. It shows the complete list when it fits, and reserves space for the expand control only when necessary. The selected group remains visible. `observeGroupRows.ts` observes an inert, complete measurement row and recalculates on container, content, and font changes; it never measures an already collapsed list.

Main model plaza and Portal homepage both consume these layout helpers. The layout helpers have no Vue, API, database, pricing or permission dependencies. Each page owns its rendered controls and lifecycle cleanup. The measurement row must use the same dimensions and typography as those controls, be `aria-hidden` and `inert`, and must not use `display: none`.

Run the pure layout checks from the repository root:

```sh
node --test extensions/sources-ui/groupRows.test.mjs
```

Main component coverage is in `frontend/src/features/sources/model-plaza/__tests__/PlazaToolbar.spec.ts`. Real browser checks must include two rows without a toggle, overflow with an expand control, resizing in both directions, long selected groups, and narrow screens.

## Recommendation control

`RecommendedGroupScope.vue` is the same Vue component in both builds, placed in the lower-right actions area. It receives a controlled `modelValue`, availability and labels; it has no initial selection, storage, network request or permission logic. The `footer-controls` slot keeps adjacent page actions independent.

`recommendationScope.ts` parses the public settings and intersects recommended IDs with each page’s already-visible API groups without changing order or granting access. Main owns an initial `all` scope; configuration arriving later does not change that selection. Portal retains its initial recommended scope. Empty or non-matching recommendations show all groups and hide the control.

The builds resolve Vue from their own dependency tree and scan this directory for Tailwind classes. No runtime code is imported from the other app.

```sh
node --test extensions/sources-ui/recommendationScope.test.mjs
```

Main’s `RecommendedGroupScope.spec.ts` checks the shared component and `SourcesModelPlazaContent.spec.ts` checks its complete page integration, including initial and asynchronously configured `all` scope.

## Shared model results and prices

`model-plaza/PlazaResults.vue` and `model-plaza/PlazaModelTable.vue` render the same model results on Main and the Portal homepage. `plazaDisplay.ts` supplies their shared model and price selection rules; `pricing.ts` resolves interval price overrides and multipliers. Platform icons and table labels also live in this directory. Pages still own API loading, the selected scope and the recommendation control described above.

Models are deduplicated by platform and model name. Search matches model names only. Within the current scope, the default row uses the offering with the lowest first-tier input price after its multiplier. All prices in that row come from that same offering; output and cache prices are not separately minimized across groups. Selecting a group uses that group's offering instead. Official reference prices are shown by default (the homepage has a visibility toggle); both pages share cache prices, price tiers and multiplier display.

Main starts with all visible groups, while Portal starts with the recommended scope when available. Sharing the table does not change either default, the backend recommendation settings or the lower-right scope control.

Run the shared display checks from the repository root:

```sh
node --test extensions/sources-ui/model-plaza/plazaDisplay.test.mjs
pnpm --dir frontend test:run src/features/sources/model-plaza/__tests__/SharedPlazaTable.spec.ts
```

Verify both pages in the browser after changing the shared components, including scope changes, a selected group, official-price visibility, search, cache tiers and narrow screens.
