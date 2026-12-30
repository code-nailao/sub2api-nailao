package timing

import "strings"

// ResultAliases belongs to one HTTP attempt. Only detached scalar IDs enter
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

// These prefixes restrict the allowed wire values. They never establish
// provenance: the parser must supply an ID from the corresponding typed field.
func safeResultID(id, prefix string) string {
	if !strings.HasPrefix(id, prefix) || len(id) == len(prefix) || strings.ContainsAny(id, ".:") {
		return ""
	}
	return SafeID(id)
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

func (a *ResultAliases) ObserveResponse(id string) {
	if safeResultID(id, "resp_") == "" || a.response != "" && a.response != id {
		a.invalid = true
	} else if a.response == "" {
		a.response = strings.Clone(id)
	}
}

func (a *ResultAliases) ObserveMessage(id string) {
	if safeResultID(id, "msg_") == "" || a.message != "" && a.message != id {
		a.messageConflict = true
	} else if a.message == "" {
		a.message = strings.Clone(id)
	}
}

// An earlier response.created or output_item event can contradict the
// terminal. Neither can supply an ID absent from the terminal itself.
func (a *ResultAliases) Terminal(id string, hasMessage, stream bool) {
	if a.terminal {
		a.invalid = true
	}
	a.ObserveResponse(id)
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

// PendingResponseID lets the gateway compare its forward result against an
// already checked ID. No unchecked value from the result enters the recorder.
func (a *ResultAliases) PendingResponseID() string {
	if a == nil || a.invalid || !a.dispatched {
		return ""
	}
	return a.response
}

func (a *ResultAliases) Confirm() {
	a.confirmed = a.PendingResponseID() != ""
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
		a.ResponseID, a.MessageID = result.response, result.message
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
			a.StatusCode < 200 || a.StatusCode >= 300 || safeResultID(a.ResponseID, "resp_") == "" {
			a.ResponseID, a.MessageID = "", ""
			continue
		}
		a.MessageID = safeResultID(a.MessageID, "msg_")
	}
}
