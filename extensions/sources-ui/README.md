# Shared display components and layout helpers

Main and Portal consume the same [Vue UI configuration](build.mjs) and [semantic component styles](base.css), using their own dependency roots. Shared model plaza components stay independent of router, billing and identity services. See [UI build, preview and verification](../../docs/sources/UI-V2.md).

`groupRows.ts` fits the measured widths of group buttons within two rows. It shows the complete list when it fits, and reserves space for the expand control only when necessary. The selected group remains visible. `observeGroupRows.ts` observes an inert, complete measurement row and recalculates on container, content, and font changes; it never measures an already collapsed list.

The shared model plaza toolbar uses these layout helpers, which have no Vue, API, database, pricing or permission dependencies. The toolbar owns its rendered controls and lifecycle cleanup. The measurement row must use the same dimensions and typography as those controls, be `aria-hidden` and `inert`, and must not use `display: none`.

Run the pure layout checks from the repository root:

```sh
node --test extensions/sources-ui/groupRows.test.mjs
```

Main component coverage is in `frontend/src/features/sources/model-plaza/__tests__/PlazaToolbar.spec.ts`. Real browser checks must include two rows without a toggle, overflow with an expand control, resizing in both directions, long selected groups, and narrow screens.

## Recommendation control

`RecommendedGroupScope.vue` is the same Vue component in both builds, placed in the lower-right actions area. It receives a controlled `modelValue`, availability and labels; it has no initial selection, storage, network request or permission logic. The `footer-controls` slot keeps adjacent page actions independent.

`recommendationScope.ts` parses the public settings and intersects recommended IDs with each page’s already-visible API groups without changing order or granting access. Main passes `all` as its initial scope and keeps it when configuration arrives later. Portal passes `recommended`. Empty or non-matching recommendations show all visible groups and hide the control. Switching from recommended to all keeps the selected group if it is still valid.

The builds resolve Vue from their own dependency tree and scan this directory for Tailwind classes. No runtime code is imported from the other app.

```sh
node --test extensions/sources-ui/recommendationScope.test.mjs
```

Main’s `RecommendedGroupScope.spec.ts` checks the shared component and `SourcesModelPlazaContent.spec.ts` checks its complete page integration, including initial and asynchronously configured `all` scope.

## Shared model plaza

Main’s `SourcesModelPlazaContent.vue` and Portal’s `PricingPlaza.vue` both render `model-plaza/ModelPlaza.vue`. It owns platform and group filtering, search, recommendation scope, the group summary, model results, tool prices and the official reference price toggle. The host pages provide data and the server UTC offset and handle their own loading and Markdown: Portal loads the public catalog, and Main loads the public or signed-in catalog. Main also uses the `actions` slot for current-view CSV, full CSV/Markdown/JSON exports and the public JSON address. Full exports receive the complete already-authorized response, independently of recommendation, search and group filters.

Models are deduplicated by platform and model name. The search matches model names for model rows and tool names for tool prices. Without a specific group selected, each model row uses the offering with the lowest comparable first-tier input price after its multiplier. Offerings with different currencies are not ranked as a cheapest price. All prices in that row come from the same offering. Selecting a group uses that group’s offering instead. Both pages show official reference prices by default and let users hide them. `plazaDisplay.ts` supplies the model display rules; `pricing.ts` resolves interval price overrides and multipliers. Tool prices follow the same platform, group and search filters and use the final prices from the group without a model multiplier.

Below 768px the shared toolbar places search first. Model and tool rows reuse the table cells in a card layout with visible field names and tier labels. Both layouts share the same price calculation, group selection and model ID copy action.

`PlazaGroupSummary.vue` displays the selected group’s full name, effective multiplier, description and pricing notes. The summary stays visible while that group remains selected and valid, even when search returns no matches. Clearing the selection or changing a filter that invalidates the group hides the summary.

Run the shared display checks from the repository root:

```sh
node --test extensions/sources-ui/model-plaza/plazaDisplay.test.mjs
pnpm --dir frontend test:run src/features/sources/model-plaza/__tests__/SharedPlazaTable.spec.ts
```

Verify both pages in the browser after changing the shared components, including scope changes that retain or invalidate a selected group, official price visibility on both pages, model and tool search, cache tiers and narrow screens.

Reference prices carry an independent currency and optional provenance. The shared table never hides them merely because a numeric reference is below the channel base price. Administrative reference maintenance and complete export conventions are documented in [model plaza pricing](../../docs/sources/MODEL-PLAZA-PRICING.md).
