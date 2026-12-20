package http

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestRequestLogsOnlyIncludeRouteTemplates(t *testing.T) {
	core, observed := observer.New(zap.InfoLevel)
	logger := zap.New(core)
	engine := gin.New()
	engine.Use(requestRecovery(logger), requestLogger(logger))
	engine.GET("/api/install/:token", func(c *gin.Context) { c.Status(410) })
	engine.GET("/install/:token/compose.yml", func(c *gin.Context) { panic(c.Param("token")) })
	for _, tc := range []struct {
		path, route string
		status      int
	}{
		{"/api/install/secret-value", "/api/install/:token", 410},
		{"/install/secret-value/compose.yml", "/install/:token/compose.yml", 500},
		{"/install/secret-value/unknown", "", 404},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", tc.path+"?query=secret-value", nil)
		req.Header.Set("X-Agent-Token", "secret-value")
		engine.ServeHTTP(rec, req)
		logs := observed.TakeAll()
		if rec.Code != tc.status || len(logs) != 1 || logs[0].ContextMap()["path"] != tc.route || strings.Contains(fmt.Sprint(logs), "secret-value") || strings.Contains(rec.Body.String(), "secret-value") {
			t.Fatalf("unsafe request or panic log for %s (%d)", tc.route, rec.Code)
		}
	}
}
