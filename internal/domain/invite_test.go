package domain_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
)

func TestInviteCodes(t *testing.T) {
	code := domain.NewInviteCode()
	if code == domain.NewInviteCode() {
		t.Fatal("two invite codes are the same")
	}
	if hash, err := domain.ParseInviteCode(code); err != nil || hash != domain.HashSecret(code) {
		t.Errorf("ParseInviteCode of a new code: got %x, %v", hash, err)
	}
	for _, bad := range []string{"", code[:len(code)-1], code + "0", code + "\n", " " + code, strings.ToUpper(code), domain.NewSecret()} {
		_, err := domain.ParseInviteCode(bad)
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("ParseInviteCode(%q): want ErrInvalidInput, got %v", bad, err)
		} else if len(bad) > 10 && strings.Contains(err.Error(), bad[5:]) {
			t.Errorf("the error repeats the code: %v", err)
		}
	}
	// A fact must not carry a code to the whole company, nor may one pass for a key.
	fact := domain.StoreFactInput{Content: "Join at https://punk.test/join#" + code}
	if err := fact.RejectSecrets(); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("RejectSecrets with an invite link: got %v", err)
	}
	if domain.IsKeySecret(code) {
		t.Error("an invite code passes for a key")
	}
}

func TestInviteCheckOpen(t *testing.T) {
	now := time.Now()
	open := domain.Invite{ExpiresAt: now.Add(time.Second)}
	if err := open.CheckOpen(now); err != nil {
		t.Errorf("open invite: %v", err)
	}
	used, canceled, expired := open, open, open
	used.UsedAt, canceled.CanceledAt, expired.ExpiresAt = &now, &now, now
	for want, inv := range map[string]domain.Invite{"used": used, "canceled": canceled, "expired": expired} {
		if err := inv.CheckOpen(now); !errors.Is(err, domain.ErrConflict) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s invite: got %v", want, err)
		}
	}
}
