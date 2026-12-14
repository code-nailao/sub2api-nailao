package service

import (
	"container/list"
	"hash/maphash"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

const (
	responsesCapabilityTTL   = 5 * time.Minute
	responsesCapabilityLimit = 4096
)

var responsesRouteSeed = maphash.MakeSeed()

type responsesCapabilityKey struct {
	accountID   int64
	route       uint64
	proxyID     int64
	headers     uint64
	passthrough bool
	capability  responsesCapability
}

// UpdatedAt changes on usage writes. Fingerprint the actual route instead,
// without retaining credentials, an account snapshot or a slice of the body.
func responsesCapabilityRoute(account *Account, model, protocol string) responsesCapabilityKey {
	k := responsesCapabilityKey{
		accountID:   account.ID,
		passthrough: account.IsOpenAIPassthroughEnabled(),
		route: maphash.Comparable(responsesRouteSeed, [...]string{
			model, protocol, account.Platform, account.Type, account.GetCredential("base_url"),
			account.GetCredential("api_key"), account.GetCredential("access_token"),
			account.GetCredential("project_id"), account.GetChatGPTAccountID(),
			account.GetExtraString(openai_compat.ExtraKeyResponsesMode),
		}),
	}
	if account.ProxyID != nil {
		k.proxyID = *account.ProxyID
	}
	if account.IsHeaderOverrideEnabled() {
		switch raw := account.Credentials[credKeyHeaderOverrides].(type) {
		case map[string]any:
			k.headers = modelMappingSignature(raw)
		case map[string]string:
			for name, value := range raw {
				k.headers += maphash.Comparable(responsesRouteSeed, [2]string{name, value})
			}
		}
	}
	return k
}

type responsesCapabilityEntry struct {
	position *list.Element
	expires  time.Time
}

// Independent per gateway. Equal lifetimes let us evict in observation order
// without a sweeper. Reading a rejection never prolongs its lifetime.
type responsesCapabilityMemory struct {
	until   atomic.Int64
	mu      sync.RWMutex
	entries map[responsesCapabilityKey]responsesCapabilityEntry
	order   list.List
}

// Skip inspecting request bodies when no observations can still apply.
func (m *responsesCapabilityMemory) active() bool {
	until := m.until.Load()
	return until != 0 && time.Now().UnixNano() < until
}

func (m *responsesCapabilityMemory) remember(account *Account, model, protocol string, capability responsesCapability) {
	if capability == 0 || capability&(capability-1) != 0 || account == nil || account.ID <= 0 ||
		strings.TrimSpace(model) == "" || strings.TrimSpace(protocol) == "" {
		return
	}
	key := responsesCapabilityRoute(account, model, protocol)
	key.capability = capability
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entries == nil {
		m.entries = make(map[responsesCapabilityKey]responsesCapabilityEntry)
	}
	position := m.entries[key].position
	if position != nil {
		m.order.MoveToBack(position)
	} else {
		if len(m.entries) >= responsesCapabilityLimit {
			oldest, _ := m.order.Remove(m.order.Front()).(responsesCapabilityKey)
			delete(m.entries, oldest)
		}
		position = m.order.PushBack(key)
	}
	expires := time.Now().Add(responsesCapabilityTTL)
	m.entries[key] = responsesCapabilityEntry{position, expires}
	m.until.Store(expires.UnixNano())
}

func (m *responsesCapabilityMemory) lookup(account *Account, model, protocol string, declared responsesCapability) responsesCapability {
	if declared == 0 || account == nil || account.ID <= 0 {
		return 0
	}
	key := responsesCapabilityRoute(account, model, protocol)
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := time.Now()
	var blocked responsesCapability
	for declared != 0 {
		key.capability = declared & -declared
		declared &^= key.capability
		if entry, ok := m.entries[key]; ok && now.Before(entry.expires) {
			blocked |= key.capability
		}
	}
	return blocked
}
