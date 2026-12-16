// A shallow view test that opts into real Select, SearchInput or Pagination
// also needs their primitive DOM elements (and native events), not stub tags.
export const realUiControls = {
  UButton: false,
  UInput: false,
  UPagination: false,
  PaginationRoot: false,
  PaginationList: false,
  PaginationListItem: false,
  PaginationPrev: false,
  PaginationNext: false,
  PaginationEllipsis: false,
  ULink: false,
  ULinkBase: false,
  PrimitiveSlot: false,
  Primitive: false,
} as const
