package dto

import "github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"

// Embed the already-authorized row so billing snapshots, model visibility,
// lookup evidence and future usage fields follow the original DTOs.
type personalUsageSummary struct {
	*UsageLog
	APIKey *usagestats.UsageListName `json:"api_key,omitempty"`
	Group  *usagestats.UsageListName `json:"group,omitempty"`
}

type adminUsageSummary struct {
	*AdminUsageLog
	User    *usagestats.UsageListUser `json:"user,omitempty"`
	APIKey  *usagestats.UsageListName `json:"api_key,omitempty"`
	Group   *usagestats.UsageListName `json:"group,omitempty"`
	Account *usagestats.UsageListName `json:"account,omitempty"`
}

func (l *UsageLog) listNames(view *usagestats.UsageListSummary) (key, group *usagestats.UsageListName) {
	// Never fall back to full nested objects, even if a repository supplied them.
	l.User, l.APIKey, l.Group, l.Subscription = nil, nil, nil, nil
	if l.GroupID != nil {
		group = view.Groups[*l.GroupID]
	}
	return view.Keys[l.APIKeyID], group
}

func PersonalUsageList(items []UsageLog, view *usagestats.UsageListSummary) any {
	if view == nil {
		return items
	}
	out := make([]personalUsageSummary, len(items))
	for i := range items {
		key, group := items[i].listNames(view)
		out[i] = personalUsageSummary{UsageLog: &items[i], APIKey: key, Group: group}
	}
	return out
}

func AdminUsageList(items []AdminUsageLog, view *usagestats.UsageListSummary) any {
	if view == nil {
		return items
	}
	out := make([]adminUsageSummary, len(items))
	for i := range items {
		row := &items[i]
		key, group := row.listNames(view)
		row.Account = nil
		out[i] = adminUsageSummary{AdminUsageLog: row, User: view.Users[row.UserID],
			APIKey: key, Group: group, Account: view.Accounts[row.AccountID]}
	}
	return out
}
