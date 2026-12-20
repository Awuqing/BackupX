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

func TestLoginOTPDoesNotFallBackToAlerts(t *testing.T) {
	_, svc, sms, _, _, _ := newDashboardNotificationTestDeps(t)
	ctx := t.Context()
	target, err := svc.Create(ctx, NotificationUpsertInput{Name: "gateway", Type: "webhook", Enabled: true, Config: map[string]any{"url": "https://sms.invalid/"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SendAuthSMSOTP(ctx, "5550100", "123456"); err == nil || len(sms.messages) > 0 {
		t.Fatal("sent an OTP before explicit binding")
	}
	if err := svc.SetLoginOTP(ctx, target.ID, assignLoginOTP(target, "https://sms.invalid/", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, NotificationUpsertInput{Name: "newest", Type: "webhook", Enabled: true, OnFailure: true, Config: map[string]any{"url": "https://alerts.invalid/"}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendAuthSMSOTP(ctx, "5550100", "123456"); err != nil {
		t.Fatal(err)
	}
	if len(sms.messages) != 1 || sms.lastConfig["url"] != "https://sms.invalid/" || sms.messages[0].Fields["phone"] != "5550100" {
		t.Fatal("SMS went to an unexpected destination")
	}
	if err := svc.SendAuthSMSOTP(ctx, "1,2", "123456"); err == nil || len(sms.messages) != 1 {
		t.Fatal("accepted ambiguous SMS recipient")
	}

	mailer := &fakeNotifier{typeName: "email"}
	svc.registry.Register(mailer)
	mail, err := svc.Create(ctx, NotificationUpsertInput{Name: "mail", Type: "email", Enabled: true, Config: map[string]any{"host": "mail.invalid", "port": 465, "to": "alerts@example.org"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetLoginOTP(ctx, mail.ID, assignLoginOTP(mail, "mail.invalid:465", 0)); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"a@example.org,b@example.org", "a@example.org\r\nBcc: b@example.org", "a@example.org\r\n", "a\u200b@example.org", ""} {
		if err := svc.SendAuthEmailOTP(ctx, addr, "123456"); err == nil {
			t.Fatal("accepted invalid OTP mailbox")
		}
	}
	if err := svc.SendAuthEmailOTP(ctx, "user@example.org", "123456"); err != nil {
		t.Fatal(err)
	}
	if len(mailer.messages) != 1 || mailer.lastConfig["to"] != "user@example.org" {
		t.Fatal("mail went to an unexpected recipient")
	}
}
