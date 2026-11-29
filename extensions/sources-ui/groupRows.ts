export interface GroupRowsInput {
  width: number;
  gap: number;
  leadingWidth: number;
  groups: { id: number; width: number }[];
  selectedId: number | "all";
  moreWidth: (hiddenCount: number) => number;
  maxRows?: number;
}

export interface GroupRowsResult {
  visibleIds: number[];
  hiddenCount: number;
  canCollapse: boolean;
  controlBeforeGroups?: boolean;
}

/** Fit measured flex items, reserving the control only when the full list overflows. */
export function fitGroupRows(input: GroupRowsInput): GroupRowsResult {
  const { width, groups } = input;
  const all = { visibleIds: groups.map((group) => group.id), hiddenCount: 0, canCollapse: false };
  if (!(width > 0) || !Number.isFinite(width) || groups.length === 0) return all;

  const maxRows = Math.max(1, Math.floor(input.maxRows ?? 2));
  const gap = Math.max(0, input.gap);
  const fits = (widths: number[]): boolean => {
    let rows = 1;
    let used = 0;
    for (let index = 0; index < widths.length; index++) {
      const itemWidth = Math.min(width, Math.max(0, widths[index]));
      if (index === 0) {
        used = itemWidth;
      } else if (used + gap + itemWidth <= width) {
        used += gap + itemWidth;
      } else {
        if (++rows > maxRows) return false;
        used = itemWidth;
      }
    }
    return true;
  };

  if (fits([input.leadingWidth, ...groups.map((group) => group.width)])) return all;

  const selected = groups.find((group) => group.id === input.selectedId);
  function findLayout(controlBeforeGroups: boolean): GroupRowsResult | undefined {
    for (let count = groups.length - 1; count >= 0; count--) {
      const visible = groups.slice(0, count);
      if (selected && !visible.includes(selected)) visible.unshift(selected);
      const hiddenCount = groups.length - visible.length;
      if (hiddenCount === 0) continue;
      const widths = visible.map((group) => group.width);
      if (controlBeforeGroups) widths.unshift(input.moreWidth(hiddenCount));
      else widths.push(input.moreWidth(hiddenCount));
      if (fits([input.leadingWidth, ...widths])) {
        return {
          visibleIds: visible.map((group) => group.id), hiddenCount, canCollapse: true,
          ...(controlBeforeGroups ? { controlBeforeGroups: true } : {}),
        };
      }
    }
  }
  const trailingControl = findLayout(false);
  if (trailingControl?.visibleIds.length) return trailingControl;
  // A long first/selected group can otherwise consume the entire second row.
  const leadingControl = findLayout(true);
  if (leadingControl?.visibleIds.length) return leadingControl;
  if (trailingControl) return trailingControl;
  // Very narrow containers may need separate rows for the leading button,
  // selection and control. Keep the selection visible rather than dropping it.
  const visibleIds = selected ? [selected.id] : [];
  const hiddenCount = groups.length - visibleIds.length;
  return { visibleIds, hiddenCount, canCollapse: hiddenCount > 0 };
}
