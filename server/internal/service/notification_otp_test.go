package service

import (
	"testing"
)

func assignLoginOTP(channel *NotificationDetail, endpoint string, previousID uint) LoginOTPChannelInput {
	enabled := true
	return LoginOTPChannelInput{Enabled: &enabled, PreviousID: &previousID, ExpectedUpdatedAt: channel.UpdatedAt, Endpoint: endpoint}
}

func TestLoginOTPAssignmentVerifiesEndpointAndProtectsIt(t *testing.T) {
	_, svc, _, _, _, _ := newDashboardNotificationTestDeps(t)
	ctx := t.Context()
	create := func(name, endpoint string) *NotificationDetail {
		item, err := svc.Create(ctx, NotificationUpsertInput{Name: name, Type: "webhook", Config: map[string]any{"url": endpoint}, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	for i, raw := range []string{"http://sms.invalid", "https://user@sms.invalid", "https://sms.invalid/#foo"} {
		item := create(raw, raw)
		if svc.SetLoginOTP(ctx, item.ID, assignLoginOTP(item, raw, 0)) == nil {
			t.Errorf("accepted endpoint %d", i)
		}
	}
	endpoint := "https://sms.invalid/service"
	target := create("gateway", endpoint)
	if err := svc.SetLoginOTP(ctx, target.ID, assignLoginOTP(target, "https://other.invalid", 0)); err == nil {
		t.Fatal("assigned the wrong endpoint")
	}
	if err := svc.SetLoginOTP(ctx, target.ID, assignLoginOTP(target, endpoint, 0)); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, target.ID)
	if err != nil || !got.LoginOTP {
		t.Fatalf("missing login binding: %v", err)
	}
	if _, err := svc.Update(ctx, target.ID, NotificationUpsertInput{Name: "not allowed", Type: "webhook", Config: map[string]any{"url": endpoint}}); err == nil {
		t.Fatal("updated login binding")
	}
	if err := svc.Delete(ctx, target.ID); err == nil {
		t.Fatal("deleted login binding")
	}
}
