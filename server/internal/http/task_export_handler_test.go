package http

import (
	"strings"
	"testing"

	"backupx/server/internal/service"
)

func TestTransferRejectsAmbiguousExportsAndOversizedImports(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"ids=", "ids=x", "ids=1,x", "ids=1&ids=2", "ids=0", "ids=1,"} {
		doAccountRequest(t, router, session.Token, "GET", "/backup/tasks/export?"+suffix, "", 400)
	}
	doAccountRequest(t, router, session.Token, "GET", "/backup/tasks/export", "", 200)
	doAccountRequest(t, router, session.Token, "POST", "/backup/tasks/import", strings.Repeat(" ", (1<<20)+1), 413)
}
