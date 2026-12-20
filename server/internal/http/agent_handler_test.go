package http

import (
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentSpecRequiresCompatibleHANAClient(t *testing.T) {
	for _, tt := range []struct {
		kind, protocol string
		allowed        bool
	}{{"mysql", "", true}, {"saphana", "", false}, {"saphana", "1", true}} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/test", nil)
		c.Request.Header.Set("X-BackupX-HANA", tt.protocol)
		sendAgentSpec(c, tt.kind, gin.H{"dbPassword": "private-fixture"})
		if strings.Contains(rec.Body.String(), "private-fixture") != tt.allowed || !tt.allowed && rec.Code != http.StatusConflict {
			t.Errorf("kind=%s protocol=%s status=%d", tt.kind, tt.protocol, rec.Code)
		}
	}
}
