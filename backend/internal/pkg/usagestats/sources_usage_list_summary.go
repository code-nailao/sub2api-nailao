package usagestats

import "time"

// UsageListSummary belongs to one list request. The handler selects the scope,
// then the repository fills only references from the authorized, paged rows.
// It is deliberately excluded from the filter digest used by exact exports.
type UsageListSummary struct {
	Admin    bool
	Language string
	Users    map[int64]*UsageListUser
	Keys     map[int64]*UsageListName
	Groups   map[int64]*UsageListName
	Accounts map[int64]*UsageListName
}

type UsageListName struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type UsageListUser struct {
	ID        int64      `json:"id"`
	Email     string     `json:"email"`
	Username  string     `json:"username"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}
