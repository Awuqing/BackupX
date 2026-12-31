package http

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"backupx/server/internal/notify"
	"backupx/server/internal/repository"
	"backupx/server/internal/security"
	"backupx/server/internal/service"
	"backupx/server/internal/storage/codec"
	"github.com/gin-gonic/gin"
)

// Keep the normal email validation and masking, but collect delivery locally.
type notificationMailbox struct {
	*notify.EmailNotifier
	configs  []map[string]any
	messages []notify.Message
	failure  error
}

func (m *notificationMailbox) Send(_ context.Context, config map[string]any, message notify.Message) error {
	if m.failure != nil {
		return m.failure
	}
	m.configs = append(m.configs, config)
	m.messages = append(m.messages, message)
	return nil
}

func TestNotificationHTTPDraftAndSavedDelivery(t *testing.T) {
	_, _, db := newTestHTTPRouterWithDB(t)
	mailbox := &notificationMailbox{EmailNotifier: notify.NewEmailNotifier()}
	notifications := service.NewNotificationService(repository.NewNotificationRepository(db), notify.NewRegistry(mailbox), codec.NewConfigCipher("local-mailbox-test"))
	handler := NewNotificationHandler(notifications, nil)
	router := gin.New()
	api := router.Group("/api/notifications")
	api.GET("", handler.List)
	api.GET("/:id", handler.Get)
	api.POST("", handler.Create)
	api.PUT("/:id", handler.Update)
	api.DELETE("/:id", handler.Delete)
	api.POST("/test", handler.Test)
	api.POST("/:id/test", handler.TestSaved)
	api.PUT("/:id/login-otp", handler.SetLoginOTP)

	password, err := security.GenerateSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path string, body any, status int, code string, data any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rec := doAccountRequest(t, router, "", method, "/notifications"+path, string(raw), status)
		if strings.Contains(rec.Body.String(), password) {
			t.Fatal("unmasked channel credential in response")
		}
		var reply struct {
			Code string
			Data json.RawMessage
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &reply); err != nil || reply.Code != code {
			t.Fatalf("%s %s: got %s, want %s: %v", method, path, reply.Code, code, err)
		}
		if data != nil {
			if err := json.Unmarshal(reply.Data, data); err != nil {
				t.Fatal(err)
			}
		}
	}

	cfg := map[string]any{"host": "mail.invalid", "port": 465, "from": "backup@example.org", "to": "ops@example.org", "username": "backup", "password": password}
	form := service.NotificationUpsertInput{Name: "operations", Type: "email", Enabled: true, Config: cfg, EventTypes: []string{"restore_failed"}}
	var created service.NotificationDetail
	request("POST", "", form, 200, "OK", &created)
	if created.ID != 1 || !slices.Contains(created.MaskedFields, "password") || created.Config["password"] == nil {
		t.Fatal("missing channel ID or password placeholder")
	}
	request("POST", "", form, 409, "NOTIFICATION_NAME_EXISTS", nil)
	var channels []service.NotificationSummary
	request("GET", "", nil, 200, "OK", &channels)
	if len(channels) != 1 || channels[0].ID != created.ID {
		t.Fatal("expected a single saved channel")
	}

	// An unsaved recipient must not affect the test of the saved channel.
	cfg["to"] = "draft@example.org"
	var draft, saved struct{ Success bool }
	request("POST", "/test", form, 200, "OK", &draft)
	request("POST", "/1/test", nil, 200, "OK", &saved)
	if !draft.Success || !saved.Success || len(mailbox.configs) != 2 || mailbox.configs[0]["to"] != cfg["to"] || mailbox.configs[1]["to"] != "ops@example.org" {
		t.Fatal("draft and saved tests did not use their respective recipients")
	}

	// Keep subscriptions and the saved credential when updating only recipients.
	form.EventTypes = nil
	cfg["password"] = created.Config["password"]
	cfg["to"] = "ops@example.org,oncall@example.org"
	var updated service.NotificationDetail
	request("PUT", "/1", form, 200, "OK", &updated)
	if !slices.Equal(updated.EventTypes, created.EventTypes) || updated.Config["to"] != cfg["to"] {
		t.Fatal("recipient update lost existing subscriptions")
	}
	request("POST", "/1/test", nil, 200, "OK", nil)
	if len(mailbox.configs) != 3 || mailbox.configs[2]["to"] != cfg["to"] || mailbox.configs[2]["password"] != password {
		t.Fatal("updated channel did not use the saved password and new recipients")
	}
	for _, msg := range mailbox.messages {
		if msg.Title == "" || msg.Body == "" || msg.Fields["type"] != "email" {
			t.Fatal("incomplete test notification")
		}
		stamp, _ := msg.Fields["timestamp"].(string)
		if _, err := time.Parse(time.RFC3339, stamp); err != nil {
			t.Fatal("missing or invalid notification timestamp")
		}
	}

	cfg["host"] = "replacement.invalid"
	request("PUT", "/1", form, 400, "NOTIFICATION_CREDENTIAL_REQUIRED", nil)
	cfg["password"] = nil
	request("PUT", "/1", form, 200, "OK", nil)
	request("POST", "/1/test", nil, 200, "OK", nil)
	if len(mailbox.configs) != 4 || mailbox.configs[3]["host"] != cfg["host"] || mailbox.configs[3]["password"] != nil {
		t.Fatal("explicit credential removal did not apply to the new endpoint")
	}
	mailbox.failure = errors.New("temporary mail failure")
	request("POST", "/test", form, 400, "NOTIFICATION_TEST_FAILED", nil)
	request("POST", "/1/test", nil, 400, "NOTIFICATION_TEST_FAILED", nil)
	cfg["to"] = ""
	request("POST", "/test", form, 400, "NOTIFICATION_INVALID", nil)
	request("PUT", "/1", form, 400, "NOTIFICATION_INVALID", nil)
	if len(mailbox.configs) != 4 {
		t.Fatal("unexpected successful delivery")
	}

	for _, action := range []struct{ method, path string }{
		{"GET", "/bad"}, {"PUT", "/bad"}, {"DELETE", "/bad"}, {"POST", "/bad/test"}, {"PUT", "/bad/login-otp"},
	} {
		request(action.method, action.path, nil, 400, "INVALID_ID", nil)
	}
	request("POST", "", false, 400, "NOTIFICATION_INVALID", nil)
	request("PUT", "/1", false, 400, "NOTIFICATION_INVALID", nil)
	request("POST", "/test", false, 400, "NOTIFICATION_INVALID", nil)
	request("DELETE", "/1", nil, 200, "OK", nil)
	request("GET", "/1", nil, 404, "NOTIFICATION_NOT_FOUND", nil)
	request("PUT", "/1", form, 404, "NOTIFICATION_NOT_FOUND", nil)
	request("DELETE", "/1", nil, 404, "NOTIFICATION_NOT_FOUND", nil)
	request("POST", "/1/test", nil, 404, "NOTIFICATION_NOT_FOUND", nil)
}
