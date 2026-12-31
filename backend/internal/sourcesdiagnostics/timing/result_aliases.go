package timing

import (
	"context"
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
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// The parser must still be handling the account bound to this HTTP attempt.
func (a *ResultAliases) ForAccount(account int64) bool {
	return a != nil && account > 0 && a.account == account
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

// MessageIDDigest only accepts the complete wire form. The namespace is
// part of the hash input as well as the stored value.
func MessageIDDigest(id string) string {
	if !strings.HasPrefix(id, "msg_") {
		return ""
	}
	return ResultIDDigest(id)
}

// UsageMessage is copied out before the usage worker runs. It never refers to
// a recorder, attempt, request, response body, key material or sampling queue.
type UsageMessage struct {
	user, key, account         int64
	billing, response, message string
}

// Both destinations require the same last, confirmed HTTP attempt. Sampling
// happens later, after Finish has handed off the diagnostic snapshot.
func (r *Recorder) confirmedResult(end Final) *ResultAliases {
	a := r.last()
	if a == nil || a.Index != r.data.AttemptCount || a.Outcome != Completed ||
		a.StatusCode < 200 || a.StatusCode >= 300 || r.data.UsageRequestID == "" ||
		end.StatusCode < 200 || end.StatusCode >= 300 || end.StreamError {
		return nil
	}
	result := r.result
	if result == nil || result.invalid || !result.confirmed || end.UserID != result.user ||
		end.APIKeyID != result.key || end.AccountID != result.account || a.AccountID != result.account {
		return nil
	}
	return result
}

func (r *Recorder) UsageMessage(ctx context.Context, end Final) *UsageMessage {
	if r == nil || From(ctx) != r || ctx.Err() != nil || r.sink == nil || current.Load() != r.sink {
		return nil
	}
	result := r.confirmedResult(end)
	if result == nil || result.messageConflict || !validResultDigest(result.message, messageTag) {
		return nil
	}
	return &UsageMessage{user: result.user, key: result.key, account: result.account,
		billing: r.data.UsageRequestID, response: result.response, message: result.message}
}

// Match the worker's actual billing identity, including any request ID
// override. An observation cannot be reassigned to another result or row.
func (m *UsageMessage) Digest(user, key, account int64, billing, responseID string) string {
	if m == nil || m.user != user || m.key != key || m.account != account ||
		m.billing != billing || m.response != ResultIDDigest(responseID) {
		return ""
	}
	return m.message
}

func (r *Recorder) attachResultAliases(s *Snapshot, end Final) {
	result := r.confirmedResult(end)
	r.result = nil
	if result != nil && s.Outcome == Completed {
		a := r.last()
		a.ResponseIDDigest, a.MessageIDDigest = result.response, result.message
	}
}

// SanitizeResultAliases also runs at the storage boundary, before user IDs
// are stripped. Earlier attempts keep their normal timing and trace data.
func (s *Snapshot) SanitizeResultAliases() {
	for i := range s.Attempts {
		a := &s.Attempts[i]
		a.UsageMessageWriter = false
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
		// Stamp only sampled, verified messages at the storage boundary.
		// A duplicate can be sampled even when its usage INSERT loses.
		a.UsageMessageWriter = a.MessageIDDigest != ""
	}
}
