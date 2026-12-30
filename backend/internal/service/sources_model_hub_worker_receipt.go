package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/tidwall/gjson"
	hub "sources.local/modelhub"
)

// api_type identifies the original operation, independent of the model name.
var hubGenerationTypes = map[string]string{
	hub.Text: "completions", hub.Embeddings: "embeddings", hub.Rerank: "rerank",
	hub.Decisions: "decisions", hub.Video: "video", hub.Image: "image",
	hub.Speech: "tts", hub.Transcription: "stt",
}

// hubReadReceipt only performs bounded GETs on the original account. Neither
// signed result URLs nor the polling URL from the response are followed.
func (m *ModelHub) hubReadReceipt(ctx context.Context, t *HubTask, generation bool) (HubReceipt, error) {
	if !hub.ValidID(t.UpstreamID) || hubGenerationTypes[t.Capability] == "" || hub.Capability(t.Path) != t.Capability {
		return HubReceipt{}, errHubReceipt
	}
	path := "/videos/" + t.UpstreamID
	if generation {
		path = "/generation?id=" + url.QueryEscape(t.UpstreamID)
	} else if t.Path != "/videos" {
		return HubReceipt{}, errHubReceipt
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := m.hubSend(ctx, t, http.MethodGet, path, nil)
	if err != nil {
		return HubReceipt{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK && (generation || res.StatusCode != http.StatusAccepted) {
		return HubReceipt{}, errHubUpstream
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return HubReceipt{}, errHubUpstream
	}
	if len(body) > limit {
		return HubReceipt{}, errHubReceipt
	}
	if generation {
		path = "/generation"
	}
	r, _, err := hub.ParseResponse(path, t.Model, res.StatusCode, res.Header, body)
	if err != nil || r.ID != t.UpstreamID || !hub.MatchModel(t.Model, r.Model) ||
		(generation && gjson.GetBytes(body, "data.api_type").Str != hubGenerationTypes[t.Capability]) ||
		(t.PollOrigin != "" && r.PollOrigin != "" && t.PollOrigin != r.PollOrigin) {
		return HubReceipt{}, errHubReceipt
	}
	// Parsed decimal costs are canonical. Once observed, pin them even if a
	// second lookup or the ledger write fails. Never replace conflicting fees.
	if r.Cost != "" {
		if !HubCostMatches(t.Cost, r.Cost) {
			return HubReceipt{}, ErrHubConflict
		}
		t.Cost = r.Cost
	}
	return HubReceipt(r), nil
}

func (m *ModelHub) hubLookup(ctx context.Context, t *HubTask) (HubReceipt, error) {
	if t.Capability != hub.Video {
		r, err := m.hubReadReceipt(ctx, t, true)
		// A generation record has no media count. Retain the verified
		// synchronous result metadata when accounting arrives later.
		if r.Status == "completed" {
			r.Outputs = t.Outputs
		}
		return r, err
	}
	job, err := m.hubReadReceipt(ctx, t, false)
	if err != nil || job.Status == "running" || job.Status == "completed" && job.Cost != "" {
		return job, err
	}
	// A failed video can still incur a charge. Consult the generation
	// record even if the job claims zero, retaining the video's outcome.
	invoice, err := m.hubReadReceipt(ctx, t, true)
	if err != nil {
		return HubReceipt{}, err
	}
	if invoice.Status == "running" {
		return invoice, nil
	}
	if job.Status == "completed" && invoice.Status != "completed" {
		return HubReceipt{}, errHubReceipt
	}
	job.Cost = invoice.Cost
	job.InputTokens, job.OutputTokens = invoice.InputTokens, invoice.OutputTokens
	return job, nil
}

func (m *ModelHub) pollHub(ctx context.Context, t *HubTask) error {
	t.Attempts++
	r, err := m.hubLookup(ctx, t)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case errors.Is(err, ErrHubConflict):
		return m.hubPending(ctx, t, "cost_conflict", false)
	case errors.Is(err, errHubUpstream):
		return m.hubPending(ctx, t, "lookup_unavailable", t.State == "running")
	case err != nil:
		return m.hubPending(ctx, t, "invalid_receipt", false)
	case r.Status == "running":
		return m.hubPending(ctx, t, "polling", true)
	case r.Cost == "":
		return m.hubPending(ctx, t, "missing_receipt", t.State == "running")
	case t.Reason == "cost_conflict" && r.Cost == "0":
		return m.hubPending(ctx, t, "cost_conflict", false)
	}
	release := r.Status != "completed" && r.Cost == "0"
	if err = m.finish(ctx, t, r, release); err != nil {
		if !errors.Is(err, errHubReceipt) && !errors.Is(err, ErrHubConflict) {
			return m.hubPending(ctx, t, "settlement_pending", t.State == "running")
		}
		return m.hubPending(ctx, t, "cost_conflict", false)
	}
	return nil
}
