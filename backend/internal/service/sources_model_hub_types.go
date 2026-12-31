package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	hub "sources.local/modelhub"
)

type HubBinding struct {
	PollOrigins []string `json:"poll_origins,omitempty"`
	GroupID     int64    `json:"group_id"`
	AccountIDs  []int64  `json:"account_ids"`
	Icon        string   `json:"icon,omitempty"`
}
type ModelHub struct {
	cancel   context.CancelFunc
	done     chan struct{}
	db       *sql.DB
	gateway  *OpenAIGatewayService
	keys     *APIKeyService
	cache    *BillingCacheService
	bindings map[int64]HubBinding
	ledger   HubLedger
}
type HubTask struct {
	// Only used while verifying the grant against the database on admission.
	VideoSpec *hub.VideoSpec `json:"-"`

	CatalogRevision    int64   `json:"-"`
	CatalogDigest      string  `json:"-"`
	ReviewAudit        string  `json:"-"`
	ID                 string  `json:"id"`
	UserID             int64   `json:"user_id"`
	KeyID              int64   `json:"key_id"`
	GroupID            int64   `json:"group_id"`
	AccountID          int64   `json:"account_id"`
	AccountRef         string  `json:"account_ref"` // fingerprint, not a credential
	Capability         string  `json:"capability"`
	Stream             bool    `json:"stream"`
	Path               string  `json:"path"` // relative path e.g. /videos
	Model              string  `json:"model"`
	Fingerprint        string  `json:"fingerprint"`
	Rate               float64 `json:"rate"`
	Hold               float64 `json:"hold"`
	MaxCost            string  `json:"max_cost"`
	AccountRate        float64 `json:"account_rate"`
	AccountDefault     bool    `json:"account_default"`
	AccountConcurrency int     `json:"account_concurrency"`
	UserConcurrency    int     `json:"user_concurrency"`
	State              string  `json:"state"` // reserved, sending, running, review, settled, released
	UpstreamID         string  `json:"upstream_id"`
	// No arbitrary upstream URLs. Only the original trusted poll origin if region-bound.
	PollOrigin string    `json:"poll_origin"`
	Reason     string    `json:"reason"`
	Result     string    `json:"result"` // completed, failed, cancelled, expired
	Cost       string    `json:"cost"`
	Actual     float64   `json:"actual"`
	ExpiresAt  int64     `json:"expires_at"`
	Outputs    int       `json:"outputs"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
	NextAt     time.Time `json:"next_at"`
	Attempts   int       `json:"attempts"`
	// Returned only to the first successful committer for post-billing notifications.
	Settlement *UsageBillingApplyResult `json:"-"`
}
type HubReceipt struct {
	ID           string
	Model        string
	Status       string // completed, failed, cancelled, expired, running
	Cost         string // raw USD decimal, empty if unverified
	PollOrigin   string
	ExpiresAt    int64
	Outputs      int
	InputTokens  int
	OutputTokens int
}

var (
	ErrHubPlatformQuota = errors.New("platform quota not supported by this group")
	ErrHubMissing       = errors.New("hub task not found")
	ErrHubConflict      = errors.New("hub task conflict")
	ErrHubFunds         = errors.New("hub balance or quota exceeded")
	ErrHubBusy          = errors.New("hub capacity reached")
)

type HubLedger interface {
	HubReserve(context.Context, *HubTask) (*HubTask, bool, error) // actual, created, err
	HubGet(context.Context, string) (*HubTask, error)
	HubUpdate(context.Context, *HubTask, string) error                                        // guarded state transition, last string expected prior state. update only state, upstreamID, PollOrigin, Reason, NextAt, Attempts, Result, Outputs, ExpiresAt
	HubDue(context.Context, int) ([]HubTask, error)                                           // next_at due, skip review and terminal
	HubReview(context.Context, int, string) ([]HubTask, error)                                // state review
	HubFinish(context.Context, *HubTask, *UsageBillingCommand, *UsageLog, bool) (bool, error) // task has final fields, cost actual etc; bool release, if release cmd/log nil. CAS on State field (prior), atomically terminal. Returns true if first.
}
