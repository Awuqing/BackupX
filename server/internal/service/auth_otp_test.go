package service

import "testing"

func TestOTPRequiresConfiguredDeliveryOnlyWhenEnabling(t *testing.T) {
	svc, users := newTestAuthService()
	ctx := t.Context()
	if _, err := svc.Setup(ctx, SetupInput{Username: "admin", DisplayName: "Admin", Password: "local-test-pass"}); err != nil {
		t.Fatal(err)
	}
	enabled := true
	input := OTPConfigInput{CurrentPassword: "local-test-pass", Channel: "sms", Phone: "5550100", Enabled: &enabled}
	_, notifications, _, _, _, _ := newDashboardNotificationTestDeps(t)
	svc.SetNotificationService(notifications)
	if _, err := svc.ConfigureOutOfBandOTP(ctx, "1", input); err == nil || users.users[0].SMSOTPEnabled || users.users[0].Phone != "" {
		t.Fatal("accepted OTP when no channel was bound")
	}
	users.users[0].SMSOTPEnabled = true
	users.users[0].Phone = "5550101"
	input.Enabled = nil
	if _, err := svc.ConfigureOutOfBandOTP(ctx, "1", input); err == nil || !users.users[0].SMSOTPEnabled {
		t.Fatal("implicit disable")
	}
	enabled = false
	input.Enabled = &enabled
	got, err := svc.ConfigureOutOfBandOTP(ctx, "1", input)
	if err != nil || got.SMSOTPEnabled || got.Phone != "5550101" {
		t.Fatalf("disable changed phone or required a channel: %v", err)
	}
}
