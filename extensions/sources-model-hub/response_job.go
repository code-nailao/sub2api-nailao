package hub

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

func responseJobPath(path string) (string, string) {
	for _, base := range []string{"/videos", "/images/jobs", "/audio/speech/jobs"} {
		if path == base {
			return base, ""
		}
		if id, ok := strings.CutPrefix(path, base+"/"); ok && ValidID(id) {
			return base, id
		}
	}
	return "", ""
}

// The transport still has to match this candidate against configured origins.
// Never persist an upstream URL or let its path or query control a later call.
func responsePollOrigin(raw any, path string) (string, bool) {
	if raw == nil {
		return "", true
	}
	s, _ := raw.(string)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(s, "?#") ||
		(u.EscapedPath() != "/api/v1"+path && u.EscapedPath() != path) {
		return "", false
	}
	origin := "https://" + u.Host
	return origin, len(origin) <= 512
}

func responseJobOutputs(job string, fields map[string]any) int {
	count := 0
	for _, key := range []string{"url", "urls", "unsigned_urls"} {
		if fields[key] == nil {
			continue
		}
		if (key == "url") != (job == "/audio/speech/jobs") || key == "unsigned_urls" && job != "/videos" {
			return 0
		}
		links, _ := fields[key].([]any)
		if key == "url" {
			links = []any{fields[key]}
		}
		// The content route supports single-digit output indexes only.
		if len(links) == 0 || len(links) > 10 || count != 0 && count != len(links) {
			return 0
		}
		for _, item := range links {
			s, _ := item.(string)
			u, err := url.Parse(s)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
				return 0
			}
		}
		count = len(links)
	}
	return count
}

func (r *Receipt) readJob(job, expected string, status int, fields map[string]any) bool {
	if fields["id"] == nil || expected != "" && expected != r.ID {
		return false
	}
	origin, ok := responsePollOrigin(fields["polling_url"], job+"/"+r.ID)
	if !ok {
		return false
	}
	r.PollOrigin = origin
	switch fields["status"] {
	case "pending", "queued", "in_progress", "running":
		r.Status = "running"
	case "completed", "failed", "cancelled", "expired":
		r.Status = fields["status"].(string)
	default:
		return false
	}
	// Submission only acknowledges acceptance. Confirm even a purported
	// terminal status by polling the assigned job, never by submitting again.
	if status == http.StatusAccepted || r.Status == "running" {
		r.Status, r.Cost = "running", ""
		return true
	}
	if r.Status != "completed" {
		return true
	}
	if fields["error"] != nil && fields["error"] != "" {
		return false
	}
	if fields["expires_at"] != nil {
		n, _ := fields["expires_at"].(json.Number)
		expiry, err := n.Int64()
		if err != nil || expiry <= 0 || expiry > 253402300799 {
			return false
		}
		r.ExpiresAt = expiry
	}
	r.Outputs = responseJobOutputs(job, fields)
	return r.Outputs > 0
}
