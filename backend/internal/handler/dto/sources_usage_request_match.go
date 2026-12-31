package dto

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

type UsageMatchPage struct {
	response.PaginatedData
	*usagestats.RequestMatchState
}

// ApplyRequestMatch only runs on list DTOs. No alias value is returned, and
// neither a protocol-looking prefix nor an arbitrary stored string is a source.
func (u *UsageLog) ApplyRequestMatch(f usagestats.UsageLogFilters, upstream *string) {
	if f.UsageLogID == 0 && f.RequestID == "" && f.PersonalRequestID == "" && f.RequestLookup == "" && f.RequestPrefix == "" {
		return
	}
	u.RequestID = timing.SafeID(u.RequestID)
	if u.APIKey != nil {
		// The list uses the key's name. A lookup must never return its secret.
		u.APIKey.Key = ""
	}
	if f.UsageLogID != 0 && u.ID == f.UsageLogID {
		u.RequestMatch = "row"
		return
	}
	if f.RequestID != "" && u.RequestID == f.RequestID {
		u.RequestMatch = "billing"
		return
	}
	id := f.RequestLookup
	if f.PersonalRequestID != "" {
		id = f.PersonalRequestID
	}
	if f.RequestPrefix != "" {
		id = f.RequestPrefix
	}
	if id == "" {
		return
	}
	match := func(value string) bool {
		return u.RequestID == value || f.RequestPrefix != "" && strings.HasPrefix(u.RequestID, value)
	}
	bare := !strings.HasPrefix(id, "client:") && !strings.HasPrefix(id, "local:")
	switch {
	case match(id):
		u.RequestMatch = "billing"
	case bare && match("client:"+id):
		u.RequestMatch = "client"
	case bare && match("local:"+id):
		u.RequestMatch = "gateway"
	case f.RequestLookup != "" && upstream != nil && *upstream == id:
		u.RequestMatch = "upstream"
	case f.RequestPrefix == "":
		switch source := f.RequestAliases[u.ID]; source {
		case "client", "gateway", "message", "response":
			u.RequestMatch = source
		case "diagnostic", "attempt":
			if f.RequestLookup != "" {
				u.RequestMatch = source
			}
		}
	}
}
