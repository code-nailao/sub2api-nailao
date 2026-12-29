package handler

import (
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/gin-gonic/gin"
)

// PrivateConsoleLink is separate from profiles, which clients persist across sessions.
func (h *AuthHandler) PrivateConsoleLink(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return
	}

	link := gin.H{}
	role, _ := middleware.GetUserRoleFromContext(c)
	// Compare the canonical ID directly. Lists, signs and partial matches never grant access.
	if role == service.RoleAdmin && os.Getenv("SOURCES_PRIVATE_CONSOLE_ADMIN_USER_ID") == strconv.FormatInt(subject.UserID, 10) {
		if raw := os.Getenv("SOURCES_PRIVATE_CONSOLE_URL"); validPrivateConsoleURL(raw) {
			link["url"] = raw
		}
	}
	response.Success(c, link)
}

// This browser link is the only loopback exception. Match the raw spelling
// before parsing so alternate numeric hosts and port spellings cannot qualify.
var consoleLoopback = regexp.MustCompile(`^https://127\.0\.0\.1:([1-9][0-9]{3,4})/$`)

// DNS links may also have plain path segments.
var consoleHost = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,63}$`)
var consolePath = regexp.MustCompile(`^(/[a-zA-Z0-9_~-][a-zA-Z0-9._~-]*)*/?$`)

func validPrivateConsoleURL(raw string) bool {
	if match := consoleLoopback.FindStringSubmatch(raw); match != nil {
		port, err := strconv.ParseUint(match[1], 10, 16)
		return err == nil && port >= 1024
	}
	if strings.ContainsAny(raw, "[]?#%\\") || raw != strings.TrimSpace(raw) {
		return false
	}
	if _, err := urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{}); err != nil {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.User == nil && !strings.HasSuffix(u.Host, ":") &&
		len(u.Hostname()) <= 253 && consoleHost.MatchString(u.Hostname()) && consolePath.MatchString(u.Path)
}
