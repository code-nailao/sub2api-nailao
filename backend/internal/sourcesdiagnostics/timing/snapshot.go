// Package timing records bounded, content-free observations of Responses requests.
// Times are elapsed milliseconds. A nil duration means unobserved, including on errors.
package timing

import (
	"sync/atomic"
	"time"
)

const MaxAttempts = 8

const (
	Completed  = "completed"
	Failed     = "failed"
	Canceled   = "canceled"
	Incomplete = "incomplete"
	Unknown    = "unknown"
)

// Snapshot is detached from the HTTP request before delivery. Correlation fields
// are for internal lookups only. Empty IDs must not be used as join keys.
type Snapshot struct {
	RequestID         string    `json:"request_id"`
	ClientRequestID   string    `json:"client_request_id"`
	UsageRequestID    string    `json:"usage_request_id"`
	UpstreamRequestID string    `json:"upstream_request_id"`
	UserID            int64     `json:"user_id"`
	APIKeyID          int64     `json:"api_key_id"`
	AccountID         int64     `json:"account_id"`
	StartedAt         time.Time `json:"started_at"`
	Stream            bool      `json:"stream"`
	StatusCode        int       `json:"status_code"`
	Outcome           string    `json:"outcome"`
	// True requires explicit empty output and zero output usage. Missing evidence is nil.
	ZeroOutput *bool  `json:"zero_output"`
	ReadBodyMs *int64 `json:"read_body_ms"`
	AuthMs     *int64 `json:"auth_ms"`
	RoutingMs  *int64 `json:"routing_ms"`
	// Transport and forwarding observations below belong to the final attempt.
	ConnectMs      *int64    `json:"connect_ms"`
	FirstByteMs    *int64    `json:"first_byte_ms"`
	UpstreamMs     *int64    `json:"upstream_ms"`
	FirstTokenMs   *int64    `json:"first_token_ms"`
	SemanticMs     *int64    `json:"semantic_ms"`
	FirstVisibleMs *int64    `json:"first_visible_ms"`
	ForwardMs      *int64    `json:"forward_ms"`
	ResponseMs     *int64    `json:"response_ms"`
	TotalMs        *int64    `json:"total_ms"`
	AttemptCount   int       `json:"attempt_count"`
	Attempts       []Attempt `json:"attempts"`
}

// Attempt.Index starts at one. If attempts overflow, the last slot tracks the latest one.
// ForwardStartMs, StartMs, DispatchMs, ConnectStartMs and FirstByteAtMs are
// offsets from gateway ingress. StartMs uses the scheduled forward's start
// for its first attempt and the upstream wrapper's start for any retry within
// that forward. DispatchMs is observed at HTTP Do. ConnectStartMs comes from
// GetConn, and ConnectMs includes connection pool wait through GotConn.
// FirstByteMs and UpstreamMs retain their upstream wrapper origin. FirstTokenMs
// keeps the gateway's TTFT mode and service-level origin. SemanticMs and
// FirstVisibleMs use the scheduled forward's start, including on retries.
type Attempt struct {
	Index             int    `json:"index"`
	AccountID         int64  `json:"account_id"`
	UpstreamRequestID string `json:"upstream_request_id"`
	ResponseIDDigest  string `json:"response_id_digest,omitempty"`
	MessageIDDigest   string `json:"message_id_digest,omitempty"`
	StatusCode        int    `json:"status_code"`
	Outcome           string `json:"outcome"`
	ForwardStartMs    *int64 `json:"forward_start_ms"`
	StartMs           *int64 `json:"start_ms"`
	DispatchMs        *int64 `json:"dispatch_ms"`
	ConnectStartMs    *int64 `json:"connect_start_ms"`
	FirstByteAtMs     *int64 `json:"first_byte_at_ms"`
	ConnectMs         *int64 `json:"connect_ms"`
	FirstByteMs       *int64 `json:"first_byte_ms"`
	UpstreamMs        *int64 `json:"upstream_ms"`
	FirstTokenMs      *int64 `json:"first_token_ms"`
	SemanticMs        *int64 `json:"semantic_ms"`
	FirstVisibleMs    *int64 `json:"first_visible_ms"`
	ForwardMs         *int64 `json:"forward_ms"`
	// Identifies the writer generation, regardless of the billing outcome.
	UsageMessageWriter bool `json:"usage_msg_writer,omitempty"`
}

type registration struct{ enqueue func(Snapshot) }

var current atomic.Pointer[registration]

// Register installs a process-wide, nonblocking enqueue callback. The returned
// function detaches only this registration. Already running callbacks can finish.
func Register(enqueue func(Snapshot)) func() {
	if enqueue == nil {
		return func() {}
	}
	r := &registration{enqueue: enqueue}
	current.Store(r)
	return func() { current.CompareAndSwap(r, nil) }
}
