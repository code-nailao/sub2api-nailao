//go:build unit

package routes

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type consoleUsers struct {
	service.UserRepository
	users map[int64]*service.User
}

func (r *consoleUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	if user := r.users[id]; user != nil {
		copy := *user
		return &copy, nil
	}
	return nil, service.ErrUserNotFound
}

func (*consoleUsers) GetUserAvatar(context.Context, int64) (*service.UserAvatar, error) {
	return nil, nil
}

func TestPrivateConsoleLink(t *testing.T) {
	const (
		idKey  = "SOURCES_PRIVATE_CONSOLE_ADMIN_USER_ID"
		urlKey = "SOURCES_PRIVATE_CONSOLE_URL"
		target = "https://console.example.test/tools/"
	)
	now := time.Now()
	owner := &service.User{ID: 1, Role: service.RoleAdmin, Status: service.StatusActive, LastActiveAt: &now}
	other := &service.User{ID: 2, Role: service.RoleAdmin, Status: service.StatusActive, LastActiveAt: &now}
	repo := &consoleUsers{users: map[int64]*service.User{owner.ID: owner, other.ID: other}}
	cfg := &config.Config{}
	cfg.JWT.Secret = rand.Text() + rand.Text()
	cfg.JWT.AccessTokenExpireMinutes = 5
	auth := service.NewAuthService(nil, repo, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	jwt := middleware.NewJWTAuthMiddleware(auth, service.NewUserService(repo, nil, nil, nil), nil, nil)
	router := gin.New()
	RegisterAuthRoutes(router.Group("/api/v1"), &handler.Handlers{Auth: &handler.AuthHandler{}}, jwt,
		func(c *gin.Context) { c.Next() }, nil, nil, nil)
	ownerToken, err := auth.GenerateToken(t.Context(), owner)
	require.NoError(t, err)
	otherToken, err := auth.GenerateToken(t.Context(), other)
	require.NoError(t, err)
	id := strconv.FormatInt(owner.ID, 10)
	read := func(token string, status int, want string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/private-console-link?user_id="+id, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
		if status == http.StatusOK {
			require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
			require.JSONEq(t, want, gjson.Get(w.Body.String(), "data").Raw)
		}
		if want == "{}" {
			require.NotContains(t, w.Body.String(), target)
		}
	}

	t.Setenv(urlKey, target)
	for _, invalid := range []string{"", "0", "-1", "+" + id, "0" + id, id + ",2", id + " "} {
		t.Setenv(idKey, invalid)
		read(ownerToken, http.StatusOK, "{}")
	}
	t.Setenv(idKey, id)
	read("", http.StatusUnauthorized, "{}")
	read(ownerToken, http.StatusOK, `{"url":"`+target+`"}`)
	read(otherToken, http.StatusOK, "{}")

	const loopback = "https://127.0.0.1:1024/"
	for _, valid := range []string{loopback, "https://127.0.0.1:65535/", "https://console.example.test:443/tools/"} {
		t.Setenv(urlKey, valid)
		read(ownerToken, http.StatusOK, `{"url":"`+valid+`"}`)
		read(otherToken, http.StatusOK, "{}")
	}
	for _, invalid := range []string{
		"https://127.0.0.1/", "https://127.0.0.1:443/", "https://127.0.0.1:1023/",
		"https://127.0.0.1:65536/", "https://127.0.0.1:01024/", "https://127.0.0.1:1024",
		"http://127.0.0.1:1024/", "HTTPS://127.0.0.1:1024/", "https://user@127.0.0.1:1024/",
		"https://127.0.0.2:1024/", "https://[::1]:1024/", "https://192.0.2.1:1024/",
		"https://127.1:1024/", "https://0177.0.0.1:1024/", "https://127.0.0.1.:1024/",
		"https://0x7f000001:1024/", "https://2130706433:1024/", "https://localhost:1024/",
		loopback + "/", loopback + "tools", loopback + "./", loopback + "%2f",
		loopback + "?", loopback + "?next=other", loopback + "#", loopback + "#fragment",
		"", "//console.test", "http://console.test", "javascript:void(0)", "https://",
		"https://user@console.test", target + "?", target + "?next=other", target + "#fragment",
		target + "%0a", target + "../", target + "\\other", target + "\n", "https://bad..test", "https://[console.test]",
		"https://console.localhost", "https://0x7f000001", "https://console.test:65536",
	} {
		t.Setenv(urlKey, invalid)
		read(ownerToken, http.StatusOK, "{}")
	}
	t.Setenv(urlKey, target)
	t.Setenv(idKey, strconv.FormatInt(other.ID, 10))
	read(ownerToken, http.StatusOK, "{}")
	read(otherToken, http.StatusOK, `{"url":"`+target+`"}`)
	// The original JWT still says admin. The current account controls access.
	other.Role = service.RoleUser
	read(otherToken, http.StatusOK, "{}")
	other.Role = service.RoleAdmin
	other.Status = service.StatusDisabled
	read(otherToken, http.StatusUnauthorized, "{}")
	other.Status = service.StatusActive
	other.TokenVersion++
	read(otherToken, http.StatusUnauthorized, "{}")
}
