package http

import (
	"testing"

	"backupx/server/internal/service"
)

func TestBatchTasksValidateWholeSelectionBeforeChanges(t *testing.T) {
	router, auth := newTestHTTPRouter(t)
	session, err := auth.Setup(t.Context(), service.SetupInput{Username: "admin", Password: "password-123", DisplayName: "Admin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"run", "toggle", "delete"} {
		for _, body := range []string{`{"ids":[1,0],"enabled":false}`, `{"ids":[1,1],"enabled":true}`, `{"ids":[],"enabled":true}`} {
			doAccountRequest(t, router, session.Token, "POST", "/backup/tasks/batch/"+action, body, 400)
		}
	}
	const toggle = "/backup/tasks/batch/toggle"
	for _, body := range []string{`{"ids":[1]}`, `{"ids":[1],"enabled":null}`} {
		doAccountRequest(t, router, session.Token, "POST", toggle, body, 400)
	}
	doAccountRequest(t, router, session.Token, "POST", toggle, `{"ids":[1],"enabled":false}`, 200)
}
