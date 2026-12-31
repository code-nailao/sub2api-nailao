package handler

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func (h *Handlers) PersonalInflight(c *gin.Context) { h.listInflight(c, false) }
func (h *Handlers) AdminInflight(c *gin.Context)    { h.listInflight(c, true) }

func (h *Handlers) listInflight(c *gin.Context, admin bool) {
	c.Header("Cache-Control", "private, no-store")
	sub, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || sub.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	ctx := c.Request.Context()
	role, _ := middleware.GetUserRoleFromContext(c)
	method := c.GetString("auth_method")
	principal := adminaccess.FromContext(ctx)
	// User JWT middleware sets a subject and role but no auth_method.
	// The same routes are also mounted on the internal MCP dispatcher.
	authorized := (role == service.RoleUser || role == service.RoleAdmin) && (method == "" || method == "jwt") && principal == nil
	if admin {
		authorized = role == service.RoleAdmin && (method == "jwt" || method == service.AuditAuthMethodAdminAPIKey)
	}
	if !authorized || adminaccess.RestrictedFromContext(ctx) != nil || service.IsTeamRequest(ctx) {
		response.Forbidden(c, "Not authorized to view live usage")
		return
	}
	f, ok := sourcesinflight.Parse(c.Request.URL.RawQuery, sub.UserID, admin)
	if !ok {
		response.BadRequest(c, "Invalid live usage filter")
		return
	}
	// A legacy key may resolve to the same operator as a session without
	// carrying a stable key identity. Keep its read budget independent.
	if method == service.AuditAuthMethodAdminAPIKey &&
		(principal == nil || principal.CreatorID <= 0 || strings.TrimSpace(principal.KeyID) == "") {
		f = f.WithoutSharing()
	}
	response.Success(c, h.Inflight.List(ctx, f))
}

const inflightScopeKey = "sources.inflight.scope"

type inflightScope struct {
	store   *sourcesinflight.Store
	started time.Time
	http    *sourcesinflight.Lease
}

// ObserveInflight wraps the existing endpoint middleware. It never reads
// credentials or bodies. Creation waits for the authenticated model hook.
func (h *Handlers) ObserveInflight(next gin.HandlerFunc) gin.HandlerFunc {
	if h.Inflight == nil {
		return next
	}
	return func(c *gin.Context) {
		scope := &inflightScope{store: h.Inflight, started: time.Now()}
		c.Set(inflightScopeKey, scope)
		defer func() {
			// Disconnect can precede upstream drain and a metered handoff.
			scope.http.End()
		}()
		next(c)
	}
}

func inflightOwner(c *gin.Context) (*inflightScope, sourcesinflight.Start) {
	var in sourcesinflight.Start
	v, _ := c.Get(inflightScopeKey)
	scope, _ := v.(*inflightScope)
	key, _ := middleware.GetAPIKeyFromContext(c)
	sub, ok := middleware.GetAuthSubjectFromContext(c)
	role, hasRole := middleware.GetUserRoleFromContext(c)
	// A wallet principal is not proof of the person making a team request.
	// Never attribute it to a personal subject or fall back to an ops key.
	if scope == nil || !ok || sub.UserID <= 0 || key == nil || key.ID <= 0 || key.User == nil ||
		key.UserID != sub.UserID || key.User.ID != sub.UserID || key.IsTeamKey() ||
		service.IsTeamRequest(c.Request.Context()) || !hasRole || role != key.User.Role ||
		!key.User.IsActive() || key.User.DeletedAt != nil || (role != service.RoleUser && role != service.RoleAdmin) {
		return nil, in
	}
	in.UserID, in.APIKeyID, in.UserEmail = sub.UserID, key.ID, key.User.Email
	if key.GroupID != nil {
		in.GroupID = *key.GroupID
		if key.Group != nil && key.Group.ID == in.GroupID {
			in.GroupName = key.Group.Name
		}
	}
	return scope, in
}

// setUsageAccount preserves the existing ops selection and copies only the
// selected ID and display name. No account object is retained or fetched.
func setUsageAccount(c *gin.Context, account *service.Account) {
	if c == nil || account == nil {
		return
	}
	setOpsSelectedAccount(c, account.ID, account.Platform)
	if c.Request != nil {
		sourcesinflight.From(c.Request.Context()).Attempt(account.ID, account.Name)
	}
}

func beginInflightHTTP(c *gin.Context, model string, stream bool) {
	if c.Request.Method != http.MethodPost {
		return
	}
	switch GetInboundEndpoint(c) {
	case EndpointMessages, EndpointChatCompletions, EndpointResponses, EndpointResponsesCompact,
		EndpointEmbeddings, EndpointSystemOne, EndpointGeminiModels, EndpointImagesGenerations, EndpointImagesEdits:
	default:
		return
	}
	path := c.Request.URL.Path
	if strings.HasSuffix(path, "/count_tokens") || strings.HasSuffix(path, ":countTokens") || strings.HasSuffix(path, "/async") {
		return
	}
	scope, in := inflightOwner(c)
	if scope == nil || scope.http != nil {
		return
	}
	ctx := c.Request.Context()
	if ctx.Err() != nil {
		return
	}
	in.StartedAt, in.Model, in.Stream = scope.started, clientRequestedModel(c, model), stream
	// Use the complete, qualified display ID. Never synthesize a random
	// billing fallback or use the handshake ID for WebSocket turns.
	if id, _ := ctx.Value(ctxkey.ClientRequestID).(string); id != "" {
		in.RequestID = "client:" + id
	} else if id, _ := ctx.Value(ctxkey.RequestID).(string); id != "" {
		in.RequestID = "local:" + id
	}
	l := scope.store.Begin(in)
	if l == nil {
		return
	}
	scope.http = l
	c.Request = c.Request.WithContext(sourcesinflight.WithLease(ctx, l))
	if w, ok := c.Writer.(*opsCaptureWriter); ok && stream {
		if state, _ := w.lockActiveWrite(); state != nil {
			state.streamStarted = l.Streaming
			state.mu.Unlock()
		}
	}
}

// Probe only until the first business payload, with a bounded byte budget.
// Ignore comments, transport metadata, empty deltas and role-only chunks.
func inflightSSEData(chunk []byte) bool {
	chunk = chunk[:min(len(chunk), 4096)]
	for len(chunk) > 0 {
		line, rest, _ := bytes.Cut(chunk, []byte("\n"))
		chunk = rest
		data, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		data = bytes.TrimSpace(data)
		if len(data) == 0 || data[0] != '{' {
			continue
		}
		root := gjson.ParseBytes(data)
		kind := root.Get("type").Str
		if strings.HasPrefix(kind, "response.") {
			if strings.HasSuffix(kind, ".delta") && root.Get("delta").Str != "" {
				return true
			}
			continue
		}
		if kind != "" && kind != "content_block_delta" && kind != "content_block_start" {
			continue
		}
		for _, path := range []string{"delta.text", "delta.thinking", "delta.partial_json", "content_block.text", "choices.0.delta.content", "choices.0.delta.reasoning_content", "choices.0.delta.tool_calls.0.function.name", "choices.0.delta.tool_calls.0.function.arguments", "choices.0.text", "candidates.0.content.parts.0.text", "candidates.0.content.parts.0.functionCall.name"} {
			if root.Get(path).Str != "" {
				return true
			}
		}
	}
	return false
}

func observeInflightResult(ctx context.Context, r *service.OpenAIForwardResult) {
	if r == nil {
		return
	}
	sourcesinflight.From(ctx).Result(r.FirstTokenMs, r.Usage.InputTokens, r.Usage.OutputTokens)
}
