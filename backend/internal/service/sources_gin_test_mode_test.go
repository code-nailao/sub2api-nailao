package service

import (
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMain(m *testing.M) {
	// Gin's mode is process-wide. Set it before parallel tests create contexts.
	gin.SetMode(gin.TestMode)
	m.Run()
}
