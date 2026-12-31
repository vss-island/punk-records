package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/embedder"
	"github.com/vss-island/punk-records/internal/store/memory"
)

func TestInvites(t *testing.T) {
	ctx := context.Background()
	svc := New(memory.New(), embedder.NewLocalHash(256))
	_, err := svc.UpsertCompany(ctx, "acme", "Acme")
	if err == nil {
		_, err = svc.UpsertUnit(ctx, "acme", "payments", "Payments")
	}
	if err == nil {
		_, err = svc.UpsertTeam(ctx, "acme", "payments", "checkout", "Checkout")
	}
	if err != nil {
		t.Fatal(err)
	}
	valid := domain.CreateKeyInput{Name: "priya", Role: "member", CompanySlug: "acme", TeamSlug: "checkout"}
	maintainer := asKey(t, svc, "lead", domain.RoleMaintainer, "acme", "checkout")

	_, createErr := maintainer.CreateInvite(ctx, valid)
	_, listErr := maintainer.ListOpenInvites(ctx)
	_, cancelErr := maintainer.CancelInvite(ctx, uuid.New())
	for what, err := range map[string]error{"create": createErr, "list": listErr, "cancel": cancelErr} {
		if !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("%s as a maintainer: want ErrForbidden, got %v", what, err)
		}
	}

	for what, change := range map[string]func(*domain.CreateKeyInput){
		"an admin role":              func(in *domain.CreateKeyInput) { in.Role = "admin" },
		"an admin role with no team": func(in *domain.CreateKeyInput) { in.Role, in.CompanySlug, in.TeamSlug = "admin", "", "" },
		"no team":                    func(in *domain.CreateKeyInput) { in.TeamSlug = " " },
		"no company":                 func(in *domain.CreateKeyInput) { in.CompanySlug = "" },
		"a bad name":                 func(in *domain.CreateKeyInput) { in.Name = "Priya S" },
		"no role":                    func(in *domain.CreateKeyInput) { in.Role = "" },
	} {
		in := valid
		change(&in)
		if _, err := svc.CreateInvite(ctx, in); !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("invite with %s: want ErrInvalidInput, got %v", what, err)
		}
	}

	created, err := svc.CreateInvite(ctx, valid)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if left := time.Until(created.Invite.ExpiresAt); left > domain.InviteLifetime || left < domain.InviteLifetime-time.Minute {
		t.Errorf("the invite lasts %v, want %v", left, domain.InviteLifetime)
	}
	// Whoever holds the code needs no rights of their own.
	nobody := svc.As(domain.Principal{})
	for range 2 { // looking doesn't use it up
		if inv, err := nobody.LookUpInvite(ctx, created.Code); err != nil || inv.KeyName != "priya" {
			t.Fatalf("LookUpInvite: got %+v, %v", inv, err)
		}
	}
	key, err := nobody.UseInvite(ctx, created.Code)
	if err != nil {
		t.Fatalf("UseInvite: %v", err)
	}
	p, err := svc.Authenticate(ctx, key.Secret)
	if err != nil || p.KeyName != "priya" || p.Role != domain.RoleMember || p.TeamSlug != "checkout" {
		t.Errorf("the new key: got %+v, %v", p, err)
	}
	if _, err := nobody.LookUpInvite(ctx, created.Code); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("looking up a used invite: want ErrConflict, got %v", err)
	}
	if _, err := nobody.UseInvite(ctx, domain.NewInviteCode()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("an unknown code: want ErrNotFound, got %v", err)
	}
}
