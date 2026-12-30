package timing

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// ResultAliases belongs to one HTTP attempt. Only typed matching digests enter
// the recorder. A new transport attempt discards even a completed predecessor.
type ResultAliases struct {
	user, key, account                       int64
	response, message                        string
	messageConflict                          bool
	dataSeen                                 bool
	invalid, terminal, dispatched, confirmed bool
}

func (r *Recorder) BindResponseOwner(user, key, account int64) {
	a := r.last()
	if a == nil || user <= 0 || key <= 0 || account <= 0 || a.AccountID != account ||
		a.StatusCode < 200 || a.StatusCode >= 300 || a.UpstreamMs == nil {
		return
	}
	r.result = &ResultAliases{user: user, key: key, account: account}
}

func (r *Recorder) ResultAliases() *ResultAliases {
	if r == nil {
		return nil
	}
	return r.result
}

// The versioned tags separate namespaces and contain a character outside
// SafeID's alphabet. A stored digest cannot be resubmitted as a wire ID.
const (
	responseTag = "r1$"
	messageTag  = "m1$"
)

// ResultIDDigest is shared by the gateway and the exact usage lookup. The
// caller must separately verify origin, ownership and final attempt identity.
func ResultIDDigest(id string) string {
	var tag string
	switch {
	case strings.HasPrefix(id, "resp_") && len(id) > len("resp_"):
		tag = responseTag
	case strings.HasPrefix(id, "msg_") && len(id) > len("msg_"):
		tag = messageTag
	default:
		return ""
	}
	if SafeID(id) == "" || strings.ContainsAny(id, ".:") {
		return ""
	}
	sum := sha256.Sum256([]byte("diagnostic-result\x00" + tag + id))
	return tag + hex.EncodeToString(sum[:])
}

func validResultDigest(digest, tag string) bool {
	if len(digest) != len(tag)+2*sha256.Size || !strings.HasPrefix(digest, tag) {
		return false
	}
	for _, c := range digest[len(tag):] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (a *ResultAliases) Reject() { a.invalid = true }

// Multiple independently parsed data documents within one undelimited
// event cannot prove which terminal belongs to this result.
func (a *ResultAliases) BeginData() bool {
	if a.dataSeen || a.terminal {
		a.invalid = true
	}
	a.dataSeen = true
	return !a.invalid
}

func (a *ResultAliases) ObserveResponse(digest string) {
	if !validResultDigest(digest, responseTag) || a.response != "" && a.response != digest {
		a.invalid = true
	} else if a.response == "" {
		a.response = digest
	}
}

func (a *ResultAliases) ObserveMessage(digest string) {
	if !validResultDigest(digest, messageTag) || a.message != "" && a.message != digest {
		a.messageConflict = true
	} else if a.message == "" {
		a.message = digest
	}
}

// An earlier response.created or output_item event can contradict the
// terminal. Neither can supply an ID absent from the terminal itself.
func (a *ResultAliases) Terminal(digest string, hasMessage, stream bool) {
	if a.terminal {
		a.invalid = true
	}
	a.ObserveResponse(digest)
	if !hasMessage || a.messageConflict {
		a.message = ""
	}
	a.terminal = true
	a.dispatched = !stream
}

// A complete JSON data line alone is insufficient for an SSE terminal.
func (a *ResultAliases) Dispatch() {
	if a != nil {
		a.dataSeen = false
		if a.terminal {
			a.dispatched = true
		}
	}
}

// Compare the forwarded identity without keeping the upstream ID.
func (a *ResultAliases) PendingResponseDigest() string {
	if a == nil || a.invalid || !a.dispatched {
		return ""
	}
	return a.response
}

func (a *ResultAliases) Confirm() {
	a.confirmed = a.PendingResponseDigest() != ""
}

func (r *Recorder) attachResultAliases(s *Snapshot, end Final) {
	result := r.result
	r.result = nil
	if result == nil || result.invalid || !result.confirmed || s.UserID != result.user || s.APIKeyID != result.key ||
		end.AccountID != result.account || s.AccountID != result.account || s.UsageRequestID == "" ||
		s.StatusCode < 200 || s.StatusCode >= 300 || s.Outcome != Completed {
		return
	}
	a := r.last()
	if a != nil && a.Index == s.AttemptCount && a.Outcome == Completed {
		a.ResponseIDDigest, a.MessageIDDigest = result.response, result.message
	}
}

// SanitizeResultAliases also runs at the storage boundary, before user IDs
// are stripped. Earlier attempts keep their normal timing and trace data.
func (s *Snapshot) SanitizeResultAliases() {
	for i := range s.Attempts {
		a := &s.Attempts[i]
		if i != len(s.Attempts)-1 || a.Index != s.AttemptCount || a.Index <= 0 ||
			s.UserID <= 0 || s.APIKeyID <= 0 || s.AccountID <= 0 || a.AccountID != s.AccountID || s.UsageRequestID == "" ||
			s.Outcome != Completed || a.Outcome != Completed || s.StatusCode < 200 || s.StatusCode >= 300 ||
			a.StatusCode < 200 || a.StatusCode >= 300 || !validResultDigest(a.ResponseIDDigest, responseTag) {
			a.ResponseIDDigest, a.MessageIDDigest = "", ""
			continue
		}
		if !validResultDigest(a.MessageIDDigest, messageTag) {
			a.MessageIDDigest = ""
		}
	}
}
