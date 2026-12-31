package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	hub "sources.local/modelhub"
)

var (
	ErrHubInvalid     = errors.New("unsupported model parameters")
	ErrHubPending     = errors.New("submission needs verification")
	ErrHubRejected    = errors.New("submission rejected")
	ErrHubUnavailable = errors.New("model unavailable")
	ErrHubDuplicate   = errors.New("request already submitted")
	hubOperation      = regexp.MustCompile(`^[!-~]{1,255}$`)
)

const hubSendTimeout = 5 * time.Minute

// The public task ID never encodes a supplier's job ID. A client operation only
// identifies an existing submission under the original principal and key.
func hubID(k *APIKey, operation string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("hub:%d:%d:%d:%s", k.UserID, k.ID, *k.GroupID, operation)))
	return "hub_" + hex.EncodeToString(sum[:20])
}

func hubPersonalKey(k *APIKey) bool {
	return k != nil && k.User != nil && k.User.ID == k.UserID && k.UserID > 0 && k.ID > 0 && k.GroupID != nil && k.Group != nil && *k.GroupID == k.Group.ID &&
		k.Group.Platform == PlatformOpenAI && k.Group.SubscriptionType == SubscriptionTypeStandard && !k.IsTeamKey() && !k.IsSmartRouting() && k.SmartRoutePrimaryID == 0 && !k.IsExpired() && (k.IsActive() || k.Status == StatusAPIKeyQuotaExhausted)
}

func (m *ModelHub) VideoTask(ctx context.Context, k *APIKey, id, operation string) (*HubTask, error) {
	if m == nil || !hubPersonalKey(k) {
		return nil, ErrHubMissing
	}
	if operation != "" {
		if id != "lookup" || !hubOperation.MatchString(operation) {
			return nil, ErrHubInvalid
		}
		id = hubID(k, operation)
	}
	if !strings.HasPrefix(id, "hub_") || len(id) != 44 || !hub.ValidID(id) {
		return nil, ErrHubMissing
	}
	t, err := m.ledger.HubGet(ctx, id)
	if err != nil {
		return nil, err
	}
	if t == nil || t.ID != id || t.UserID != k.UserID || t.KeyID != k.ID || t.GroupID != *k.GroupID || t.Path != "/videos" || t.Capability != hub.Video {
		return nil, ErrHubMissing
	}
	return t, nil
}

func (m *ModelHub) PendingReview(ctx context.Context, before string) ([]HubTask, string, error) {
	if m == nil || m.ledger == nil {
		return nil, "", nil
	}
	if before != "" && !hub.ValidID(before) {
		return nil, "", ErrHubInvalid
	}
	const size = 50
	rows, err := m.ledger.HubReview(ctx, size+1, before)
	if err != nil {
		return nil, "", err
	}
	if len(rows) > size {
		return rows[:size], rows[size-1].ID, nil
	}
	return rows, "", nil
}

// HubSubmission is constructed only after the published model and the complete
// parameter set have been validated. The request body is never queued to disk.
type HubSubmission struct {
	task HubTask
	body []byte
}

func (s *HubSubmission) Input() (string, string, []byte) {
	return s.task.Capability, s.task.Model, s.body
}

func hubDecisionName(name string) bool {
	return strings.HasPrefix(name, strings.TrimSuffix(typesafe.JevLatestModel, "latest"))
}

// The native decision SDK uses short identifiers. A short name must resolve to
// exactly one authorized full ID; no prefix matching or provider switching.
func hubSelectModel(models []hub.Model, path, requested string) (hub.Model, bool) {
	cap := hub.Capability(path)
	var selected hub.Model
	for _, model := range models {
		if cap != model.Capability || requested == "" {
			continue
		}
		if model.ID != requested {
			_, suffix, ok := strings.Cut(model.ID, "/")
			if path != "/systemone" || !ok || suffix != requested || !hubDecisionName(requested) {
				continue
			}
		}
		if selected.ID != "" {
			return hub.Model{}, false
		}
		selected = model
	}
	return selected, selected.ID != ""
}

func (m *ModelHub) PrepareSubmission(ctx context.Context, k *APIKey, path, op string, raw []byte) (*HubSubmission, error) {
	if m == nil || !hubPersonalKey(k) || !k.IsActive() {
		return nil, ErrHubUnavailable
	}
	if op == "" && path != "/videos" {
		op = uuid.NewString()
	}
	if !hubOperation.MatchString(op) || len(raw) > hub.MaxRequestBytes || strings.HasSuffix(path, "/jobs") {
		return nil, ErrHubInvalid
	}
	var grant HubTask
	pub, err := m.visibleHub(ctx, *k.GroupID, &grant)
	if err != nil {
		return nil, err
	}
	if pub == nil {
		return nil, ErrHubUnavailable
	}
	sub, err := newHubSubmission(k, path, op, raw, pub.Models)
	if err != nil {
		return nil, err
	}
	sub.task.CatalogRevision, sub.task.CatalogDigest = grant.CatalogRevision, grant.CatalogDigest
	return sub, nil
}
func newHubSubmission(k *APIKey, path, op string, raw []byte, models []hub.Model) (*HubSubmission, error) {
	name := gjson.GetBytes(raw, "model")
	if name.Type != gjson.String {
		return nil, ErrHubInvalid
	}
	offer, ok := hubSelectModel(models, path, name.Str)
	if !ok {
		return nil, ErrHubUnavailable
	}
	validated := offer
	validated.ID = name.Str
	body, err := hub.Prepare(path, raw, validated)
	if err != nil {
		return nil, ErrHubInvalid
	}
	if path == "/systemone" {
		if _, short, ok := strings.Cut(offer.ID, "/"); ok {
			if !hubDecisionName(short) {
				return nil, ErrHubInvalid
			}
			body, err = sjson.SetBytes(body, "model", short)
			if err != nil {
				return nil, ErrHubInvalid
			}
		}
	}
	fp := sha256.Sum256(raw)
	t := HubTask{ID: hubID(k, op), KeyID: k.ID, UserID: k.UserID, GroupID: *k.GroupID, Model: offer.ID, Path: path, Capability: offer.Capability, MaxCost: offer.MaxCost,
		Fingerprint: hex.EncodeToString(fp[:]), Stream: offer.Capability == hub.Text && gjson.GetBytes(body, "stream").Bool(), UserConcurrency: k.User.Concurrency,
		State: "reserved", NextAt: time.Now().Add(time.Minute)}
	return &HubSubmission{task: t, body: body}, nil
}

type HubResponse struct {
	Task        *HubTask
	ContentType string
	Data        []byte
}

func (m *ModelHub) reserveSubmission(ctx context.Context, k *APIKey, sub *HubSubmission) (*HubTask, *Account, bool, error) {
	if sub == nil || !hubPersonalKey(k) || !k.IsActive() || sub.task.GroupID != *k.GroupID || sub.task.KeyID != k.ID || sub.task.UserID != k.UserID {
		return nil, nil, false, ErrHubUnavailable
	}
	b, ok := m.Binding(*k.GroupID)
	if !ok || len(b.AccountIDs) == 0 {
		return nil, nil, false, ErrHubUnavailable
	}
	base := sub.task
	if base.Capability == hub.Video {
		base.VideoSpec = hub.PreparedVideoSpec(sub.body)
	}
	if base.Capability == hub.Decisions || base.Capability == hub.Text {
		ctx = WithTextGenerationStream(ctx, base.Stream)
		if err := m.gateway.checkTextGenerationSelectionGroup(ctx, k.GroupID); err != nil {
			return nil, nil, false, ErrHubUnavailable
		}
	}
	// Spread initial selections, but only choose a different account before the
	// reservation. A successful hold pins the credential for the whole job.
	hash := sha256.Sum256([]byte(base.ID))
	start := (int(hash[0])<<8 | int(hash[1])) % len(b.AccountIDs)
	last := ErrHubUnavailable
	for i := range b.AccountIDs {
		account, err := m.EligibleAccount(ctx, b.GroupID, b.AccountIDs[(start+i)%len(b.AccountIDs)], base.Model)
		if err != nil || k.Group.RequirePrivacySet && !account.IsPrivacySet() || !AccountSupportsTextGenerationStream(ctx, account) {
			continue
		}
		task := base
		task.AccountID, task.AccountConcurrency, task.AccountRef = account.ID, account.Concurrency, HubAccountRef(account)
		if err = m.quoteHub(ctx, &task, k, account); err != nil {
			return nil, nil, false, err
		}
		saved, fresh, err := m.ledger.HubReserve(ctx, &task)
		if errors.Is(err, ErrHubBusy) {
			last = err
			continue
		}
		return saved, account, fresh, err
	}
	return nil, nil, false, last
}

// Submit owns the only paid dispatch. Reserve and the compare-and-swap send
// barrier commit separately so an interrupted sender is never restarted.
func (m *ModelHub) Submit(ctx context.Context, k *APIKey, sub *HubSubmission, w http.ResponseWriter) (HubResponse, error) {
	t, a, fresh, err := m.reserveSubmission(ctx, k, sub)
	if err != nil {
		return HubResponse{}, err
	}
	out := HubResponse{Task: t}
	if !fresh {
		if t.Capability == hub.Video {
			return out, nil
		}
		return out, ErrHubDuplicate
	}
	m.afterHubReserve(ctx, t)
	if err = ctx.Err(); err != nil {
		if e := m.finish(ctx, t, HubReceipt{}, true); e != nil {
			return out, e
		}
		return out, err
	}
	t.State, t.NextAt = "sending", time.Now().Add(hubSendTimeout+time.Minute)
	if err = m.ledger.HubUpdate(ctx, t, "reserved"); err != nil {
		return out, err
	}

	// The SQL freeze now protects the user's money. Keep the original HTTP
	// personal-spend marker alive in middleware, not as a second dispatch.
	upstream, stop := context.WithTimeout(context.Background(), hubSendTimeout)
	defer stop()
	resp, err := m.hubSend(upstream, t, http.MethodPost, t.Path, sub.body)
	if err != nil {
		if errors.Is(err, ErrNoAvailableAccounts) {
			return out, m.rejectSubmission(t)
		}
		return out, m.recordHubUnknown(t, "send_unknown")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// No retries, including after a lost provider response. Do not treat every
		// 4xx as free: conflicts/timeouts can refer to a billable earlier request.
		if !unbilledHubRejection(resp, t) {
			return out, m.recordHubUnknown(t, "rejection_unconfirmed")
		}
		switch resp.StatusCode {
		case 400, 401, 402, 403, 404, 405, 413, 415, 422, 429:
			return out, m.rejectSubmission(t)
		default:
			return out, m.recordHubUnknown(t, "send_unknown")
		}
	}
	receipt, payload, kind, parseErr := decodeHubResponse(upstream, t, resp, w)
	if hub.ValidID(receipt.ID) {
		t.UpstreamID = receipt.ID
	}
	if errors.Is(parseErr, io.ErrUnexpectedEOF) {
		return out, m.recordHubUnknown(t, "incomplete_response")
	}
	if parseErr != nil || t.UpstreamID == "" || !m.hubPollOriginAllowed(a, t.GroupID, receipt.PollOrigin) {
		return out, m.recordHubUnknown(t, "invalid_receipt")
	}
	t.PollOrigin = receipt.PollOrigin
	if err = m.acceptHubReceipt(t, receipt); err != nil {
		return out, err
	}
	if t.Capability != hub.Video && (receipt.Status == "failed" || receipt.Status == "cancelled" || receipt.Status == "expired") {
		return out, ErrHubRejected
	}
	out.ContentType, out.Data = kind, payload
	return out, nil
}

func (m *ModelHub) recordHubUnknown(t *HubTask, reason string) error {
	ctx, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if err := m.hubPending(ctx, t, reason, false); err != nil {
		return err
	}
	return ErrHubPending
}

// Even an error status may contain a receipt. Only an explicit rejection
// without an issued job or a charge can release a hold on the submit path.
func unbilledHubRejection(resp *http.Response, t *HubTask) bool {
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength {
		if r, e := hub.ParseUsage(resp.Header, nil); e == nil {
			t.UpstreamID = r.ID
		}
		return false
	}
	if !jsontext.Value(data).IsValid() {
		if r, e := hub.ParseUsage(resp.Header, nil); e == nil {
			t.UpstreamID = r.ID
		}
		return false
	}
	for _, key := range []string{"cost", "total_cost", "usage.cost", "usage.total_cost", "error.cost", "error.usage.cost", "error.metadata.cost", "error.metadata.usage.cost"} {
		if v := gjson.GetBytes(data, key); v.Exists() && v.String() != "0" {
			t.Reason = "cost_conflict"
			if hub.ValidCost(v.String()) && t.Cost == "" {
				t.Cost = v.String()
			}
		}
	}
	ids := resp.Header.Values("X-Generation-Id")
	for _, key := range []string{"id", "generation_id", "error.generation_id", "error.metadata.generation_id"} {
		if v := gjson.GetBytes(data, key); v.Exists() {
			ids = append(ids, v.Str)
		}
	}
	if len(ids) > 0 {
		for _, id := range ids {
			if !hub.ValidID(id) || id != ids[0] {
				t.Reason = "cost_conflict"
				return false
			}
		}
		t.UpstreamID = ids[0]
		return false
	}
	return t.Reason != "cost_conflict" && verifiedRejectionBody(resp.StatusCode, data) == resp.StatusCode
}

func (m *ModelHub) rejectSubmission(t *HubTask) error {
	t.Reason = "rejected"
	if err := m.finish(context.Background(), t, HubReceipt{Status: "failed", Cost: "0"}, true); err != nil {
		return err
	}
	return ErrHubRejected
}

func (m *ModelHub) acceptHubReceipt(t *HubTask, r HubReceipt) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	t.Outputs, t.ExpiresAt, t.Result = r.Outputs, r.ExpiresAt, r.Status
	if t.Capability == hub.Video || r.Cost == "" {
		t.Cost = r.Cost
		t.State = "running"
		t.NextAt = time.Now().Add(2 * time.Second)
		if t.Capability == hub.Video {
			t.NextAt = time.Now().Add(10 * time.Second)
		}
		if err := m.ledger.HubUpdate(ctx, t, "sending"); err != nil {
			return err
		}
		return nil
	}
	if err := m.finish(ctx, t, r, r.Cost == "0" && r.Status != "completed"); err != nil {
		t.Cost = r.Cost
		if !errors.Is(err, errHubReceipt) && !errors.Is(err, ErrHubConflict) {
			return m.recordHubUnknown(t, "settlement_pending")
		}
		return m.recordHubUnknown(t, "cost_conflict")
	}
	return nil
}

func decodeHubResponse(ctx context.Context, t *HubTask, resp *http.Response, w http.ResponseWriter) (HubReceipt, []byte, string, error) {
	if t.Stream {
		r, err := hubStream(ctx, t, resp, w)
		return r, nil, "", err
	}
	const limit = 128 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) == 0 || len(data) > limit || resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength {
		r, _ := hub.ParseUsage(resp.Header, nil)
		return HubReceipt{ID: r.ID}, nil, "", io.ErrUnexpectedEOF
	}
	if t.Capability == hub.Speech {
		r, err := hub.ParseUsage(resp.Header, nil)
		ct, _, mimeErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if err != nil || mimeErr != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(ct, "audio/") || ct == "audio/html" || len(data) < 8 || gjson.ValidBytes(data) {
			return HubReceipt{ID: r.ID}, nil, "", errHubReceipt
		}
		r.Status, r.Model = "completed", t.Model
		return HubReceipt(r), data, ct, nil
	}
	r, result, err := hub.ParseResponse(t.Path, t.Model, resp.StatusCode, resp.Header, data)
	if err == nil && len(result) > 0 && (t.Capability == hub.Text || t.Capability == hub.Decisions || t.Capability == hub.Rerank) {
		result, err = sjson.SetBytes(result, "id", t.ID)
	}
	return HubReceipt(r), result, "application/json", err
}
