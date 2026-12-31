package timing

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

type contextKey struct{}

// Recorder is confined to the request goroutine. Transport callbacks use
// separate atomic counters, never the recorder or the published snapshot.
type Recorder struct {
	sink         *registration
	data         Snapshot
	routingStart time.Time
	forwardStart time.Time
	attemptStart time.Time
	sent         bool
	transport    *transportTimes
	empty        bool
	output       bool
	unobserved   bool
	result       *ResultAliases
}

func Start(ctx context.Context) (context.Context, *Recorder) {
	sink := current.Load()
	if sink == nil {
		return ctx, nil
	}
	r := &Recorder{sink: sink, data: Snapshot{StartedAt: time.Now(), Outcome: Unknown}}
	return context.WithValue(ctx, contextKey{}, r), r
}

func From(ctx context.Context) *Recorder {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(contextKey{}).(*Recorder)
	return r
}

func millis(start time.Time) *int64 {
	ms := time.Since(start).Milliseconds()
	return &ms
}

func (r *Recorder) AuthDone() {
	if r != nil && r.data.AuthMs == nil {
		r.data.AuthMs = millis(r.data.StartedAt)
	}
}

func (r *Recorder) BodyRead(start time.Time) {
	if r != nil && r.data.ReadBodyMs == nil {
		r.data.ReadBodyMs = millis(start)
	}
}

func (r *Recorder) Routing(start time.Time) {
	if r != nil {
		r.routingStart = start
	}
}

// BeginForward starts a scheduled attempt. On failover the Ops routing value
// includes earlier forwards, so only the first selection is used.
func (r *Recorder) BeginForward(accountID int64, start time.Time, routingMs *int64) {
	if r == nil {
		return
	}
	if r.data.AttemptCount == 0 && routingMs != nil {
		r.data.RoutingMs = new(*routingMs)
	}
	r.data.ForwardMs = nil
	r.forwardStart = start
	r.newAttempt(accountID, start)
}

func (r *Recorder) newAttempt(accountID int64, start time.Time) {
	r.result = nil
	r.attemptStart = start
	r.transport = nil
	r.sent, r.empty, r.output, r.unobserved = false, false, false, false
	r.data.UsageRequestID = ""
	r.data.AttemptCount++
	a := Attempt{
		Index: r.data.AttemptCount, AccountID: accountID, Outcome: Unknown,
		ForwardStartMs: new(r.forwardStart.Sub(r.data.StartedAt).Milliseconds()),
		StartMs:        new(start.Sub(r.data.StartedAt).Milliseconds()),
	}
	if len(r.data.Attempts) < MaxAttempts {
		r.data.Attempts = append(r.data.Attempts, a)
	} else {
		r.data.Attempts[MaxAttempts-1] = a
	}
}

func (r *Recorder) last() *Attempt {
	if r == nil || len(r.data.Attempts) == 0 {
		return nil
	}
	return &r.data.Attempts[len(r.data.Attempts)-1]
}

func (r *Recorder) NeedsSemantic() bool {
	a := r.last()
	return a != nil && a.SemanticMs == nil
}

func (r *Recorder) SemanticAt(at time.Time) {
	if r.NeedsSemantic() {
		r.last().SemanticMs = new(at.Sub(r.forwardStart).Milliseconds())
	}
}

func (r *Recorder) NeedsVisible() bool {
	a := r.last()
	return a != nil && a.FirstVisibleMs == nil
}

func (r *Recorder) VisibleAt(at time.Time) {
	if r.NeedsVisible() {
		r.last().FirstVisibleMs = new(at.Sub(r.forwardStart).Milliseconds())
		r.output = true
	}
}

// MissingOutputEvidence disallows inferring an empty turn from a later
// completion after an event could not be classified.
func (r *Recorder) MissingOutputEvidence() {
	if r != nil {
		r.unobserved = true
	}
}

// Terminal accepts only normalized states and scalar evidence from the existing
// response parser. A terminal frame can be followed by a local forwarding error.
func (r *Recorder) Terminal(state string, empty bool) {
	if a := r.last(); a != nil {
		switch state {
		case Completed:
			a.Outcome = Completed
		case Failed:
			a.Outcome = Failed
		case Canceled:
			a.Outcome = Canceled
		case Incomplete:
			a.Outcome = Incomplete
		default:
			return
		}
		r.empty = empty
	}
}

func (r *Recorder) StreamEnd(firstToken *int, disconnected bool) {
	if a := r.last(); a != nil {
		if firstToken != nil && *firstToken >= 0 {
			ms := int64(*firstToken)
			a.FirstTokenMs = &ms
		}
		if disconnected {
			a.Outcome = Canceled
		}
	}
}

// EndForward is called before usage is queued. It never waits for accounting.
func (r *Recorder) EndForward(usageID string, hasOutput, failed, disconnected bool) {
	a := r.last()
	if a == nil {
		return
	}
	r.data.UsageRequestID = identifier(usageID)
	r.output = r.output || hasOutput
	a.ForwardMs = millis(r.attemptStart)
	r.data.ForwardMs = millis(r.forwardStart)
	switch {
	case disconnected || a.Outcome == Canceled:
		a.Outcome = Canceled
	case a.Outcome == Incomplete || (failed && a.Outcome == Unknown && a.FirstVisibleMs != nil):
		a.Outcome = Incomplete
	case failed || a.StatusCode >= 400:
		a.Outcome = Failed
	case a.Outcome == Unknown:
		a.Outcome = Completed
	}
}

// Final holds gateway context fields only. No caller-owned buffers or headers
// are retained. The durations come from request-local Ops latency readings.
type Final struct {
	APIKeyID, UserID, AccountID int64
	StatusCode                  int
	Stream, StreamError         bool
	FirstTokenMs, ResponseMs    *int64
}

func (r *Recorder) Finish(ctx context.Context, end Final) {
	if r == nil || r.sink == nil || current.Load() != r.sink {
		return
	}
	sink := r.sink
	r.sink = nil
	s := r.data
	s.TotalMs = millis(s.StartedAt)
	s.UserID, s.APIKeyID, s.AccountID = end.UserID, end.APIKeyID, end.AccountID
	s.StatusCode, s.Stream = end.StatusCode, end.Stream
	if s.RoutingMs == nil && !r.routingStart.IsZero() && s.AttemptCount == 0 {
		s.RoutingMs = millis(r.routingStart)
	}
	requestID, _ := ctx.Value(ctxkey.RequestID).(string)
	clientID, _ := ctx.Value(ctxkey.ClientRequestID).(string)
	s.RequestID, s.ClientRequestID = identifier(requestID), identifier(clientID)
	if a := r.last(); a != nil {
		s.AccountID, s.UpstreamRequestID, s.Outcome = a.AccountID, a.UpstreamRequestID, a.Outcome
		s.ConnectMs, s.FirstByteMs, s.UpstreamMs = a.ConnectMs, a.FirstByteMs, a.UpstreamMs
		s.SemanticMs, s.FirstVisibleMs = a.SemanticMs, a.FirstVisibleMs
		if end.FirstTokenMs != nil {
			a.FirstTokenMs = new(*end.FirstTokenMs)
		}
		s.FirstTokenMs = a.FirstTokenMs
		if end.ResponseMs != nil && a.UpstreamMs != nil {
			s.ResponseMs = new(*end.ResponseMs)
		}
	}
	switch {
	case ctx.Err() != nil || end.StatusCode == 499:
		s.Outcome = Canceled
	case end.StatusCode >= 400 || end.StreamError:
		s.Outcome = Failed
	}
	if r.output {
		s.ZeroOutput = new(false)
	} else if r.empty && !r.unobserved && s.Outcome == Completed {
		s.ZeroOutput = new(true)
	}
	// Transfer ownership, including the attempts backing array. Even a late
	// observation through a context copy can no longer modify this snapshot.
	r.attachResultAliases(&s, end)
	r.data = Snapshot{}
	defer func() { _ = recover() }() // A broken diagnostics sink cannot fail the gateway.
	sink.enqueue(s)
}

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	credential = regexp.MustCompile(`(?i)(^|[:._-])(sk[-_]|rk[-_]|pk[-_]|akia|asia[0-9a-z]{16}|aiza|gh[pousr]_|github_pat_|glpat-|xox[baprs]-|eyj[a-z0-9_-]+\.|bearer|basic[:._-]|authorization|password|secret|api[-_]?key|access[-_]?token|refresh[-_]?token|session[-_]?token|token[:._-]|gocspx-)`)
)

// IDPatterns lets the diagnostics reader apply the same ID checks before SQL pagination.
func IDPatterns() (valid, credentialLike string) {
	return idPattern.String(), credential.String()
}

// SafeID drops malformed, credential-like or overlong IDs rather than
// truncating two distinct correlation keys to the same value.
func SafeID(id string) string {
	if len(id) == 0 || len(id) > 128 || !idPattern.MatchString(id) || credential.MatchString(id) {
		return ""
	}
	return id
}

// A peer can echo a result ID in a correlation header, including in a
// namespaced billing key. Never reintroduce its plaintext through that path.
func SafeCorrelationID(id string) string {
	if SafeID(id) == "" || strings.Contains(id, "resp_") || strings.Contains(id, "msg_") {
		return ""
	}
	return id
}

func identifier(id string) string { return strings.Clone(SafeCorrelationID(id)) }
