package response

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestErrorLogsInternalFailureAndHidesDetail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	core, observed := observer.New(zap.WarnLevel)
	engine := gin.New()
	engine.GET("/api/test/:id", func(ctx *gin.Context) {
		SetLogger(ctx, zap.New(core))
		Error(ctx, errors.New("database password should stay private"))
	})
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/test/private-id", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
	if strings.Contains(recorder.Body.String(), "database password") {
		t.Fatalf("internal detail leaked in response: %s", recorder.Body.String())
	}
	entries := observed.All()
	if len(entries) != 1 || entries[0].Level != zap.ErrorLevel {
		t.Fatalf("observed logs = %#v, want one error", entries)
	}
	context := entries[0].ContextMap()
	if context["code"] != "INTERNAL_ERROR" || context["path"] != "/api/test/:id" || context["error_type"] == nil || strings.Contains(fmt.Sprint(context), "private") {
		t.Fatalf("unexpected log context: %#v", context)
	}
}
