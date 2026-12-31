package storetest

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vss-island/punk-records/internal/domain"
	"github.com/vss-island/punk-records/internal/store"
)

// An invite creates one key, as long as it is open. The store may hold other
// tests' invites.
func testInvites(t *testing.T, st store.Store) {
	ctx := context.Background()
	o := newOrg(t, st)
	prefix := "storetest-" + uuid.NewString()[:8]
	newSecret := func() domain.SecretHash { return domain.HashSecret(domain.NewSecret()) }
	newInvite := func(name string) domain.NewInvite {
		return domain.NewInvite{
			KeyName:     prefix + "-" + name,
			Role:        domain.RoleMaintainer,
			CompanySlug: o.company.Slug,
			TeamSlug:    o.teams[0].Slug,
			CodeHash:    domain.HashSecret(domain.NewInviteCode()),
			ExpiresAt:   time.Now().Add(time.Hour),
		}
	}
	create := func(ni domain.NewInvite) *domain.Invite {
		t.Helper()
		inv, err := st.CreateInvite(ctx, ni)
		if err != nil {
			t.Fatalf("CreateInvite: %v", err)
		}
		return inv
	}
	isOpen := func(id uuid.UUID) bool {
		t.Helper()
		open, err := st.ListOpenInvites(ctx)
		if err != nil {
			t.Fatalf("ListOpenInvites: %v", err)
		}
		return slices.ContainsFunc(open, func(i domain.Invite) bool { return i.ID == id })
	}
	wantConflict := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, domain.ErrConflict) {
			t.Errorf("%s: want ErrConflict, got %v", what, err)
		}
	}

	ni := newInvite("used")
	inv := create(ni)
	if inv.ID == uuid.Nil || inv.KeyName != ni.KeyName || inv.Role != ni.Role ||
		inv.CompanyID != o.company.ID || inv.CompanySlug != o.company.Slug ||
		inv.TeamID != o.teams[0].ID || inv.TeamSlug != o.teams[0].Slug ||
		inv.CreatedAt.IsZero() || inv.ExpiresAt.Sub(ni.ExpiresAt).Abs() > time.Millisecond || inv.UsedAt != nil || inv.CanceledAt != nil {
		t.Fatalf("created invite: got %+v", inv)
	}
	if found, err := st.FindInvite(ctx, ni.CodeHash); err != nil || found.ID != inv.ID || found.TeamID != inv.TeamID || found.CompanySlug != inv.CompanySlug {
		t.Fatalf("FindInvite: got %+v, %v", found, err)
	}
	if !isOpen(inv.ID) {
		t.Errorf("a new invite is not among the open ones")
	}
	sameName := newInvite("used")
	_, err := st.CreateInvite(ctx, sameName)
	wantConflict("a second open invite for a name", err)

	// Many people use it at once, and one gets a key.
	var (
		wg      sync.WaitGroup
		secrets [8]domain.SecretHash
		keys    [8]*domain.APIKey
		errs    [8]error
	)
	for i := range secrets {
		secrets[i] = newSecret()
		wg.Go(func() { keys[i], errs[i] = st.UseInvite(ctx, ni.CodeHash, secrets[i]) })
	}
	wg.Wait()
	created := 0
	for i, k := range keys {
		found, err := st.FindAPIKey(ctx, secrets[i])
		if errs[i] != nil {
			wantConflict("using an invite that someone else used", errs[i])
			if !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("a refused use left a key: %+v, %v", found, err)
			}
			continue
		}
		created++
		if err != nil || found.ID != k.ID || k.Name != ni.KeyName || k.Role != ni.Role ||
			found.TeamID != o.teams[0].ID || k.TeamSlug != o.teams[0].Slug || found.CompanyID != o.company.ID || k.CompanySlug != o.company.Slug {
			t.Errorf("key from the invite: got %+v, found %+v, %v", k, found, err)
		}
	}
	if created != 1 {
		t.Errorf("one invite created %d keys", created)
	}
	if found, err := st.FindInvite(ctx, ni.CodeHash); err != nil || found.UsedAt == nil {
		t.Errorf("used invite: got %+v, %v", found, err)
	}
	if isOpen(inv.ID) {
		t.Errorf("a used invite is still open")
	}
	_, err = st.CancelInvite(ctx, inv.ID)
	wantConflict("canceling a used invite", err)
	_, err = st.CreateInvite(ctx, sameName)
	wantConflict("an invite for a key that exists", err)

	canceled := newInvite("canceled")
	inv = create(canceled)
	first, err := st.CancelInvite(ctx, inv.ID)
	if err != nil || first.CanceledAt == nil {
		t.Fatalf("CancelInvite: got %+v, %v", first, err)
	}
	if again, err := st.CancelInvite(ctx, inv.ID); err != nil || again.CanceledAt == nil || !again.CanceledAt.Equal(*first.CanceledAt) {
		t.Errorf("canceling again: got %+v, %v; want no change", again, err)
	}
	_, err = st.UseInvite(ctx, canceled.CodeHash, newSecret())
	wantConflict("using a canceled invite", err)
	if isOpen(inv.ID) {
		t.Errorf("a canceled invite is still open")
	}
	create(newInvite("canceled")) // its name is free again

	expired := newInvite("expired")
	expired.ExpiresAt = time.Now().Add(-time.Second)
	inv = create(expired)
	_, err = st.UseInvite(ctx, expired.CodeHash, newSecret())
	wantConflict("using an expired invite", err)
	if isOpen(inv.ID) {
		t.Errorf("an expired invite is still open")
	}
	create(newInvite("expired"))

	// A key that takes the name first leaves the invite unused.
	taken := newInvite("taken")
	create(taken)
	if _, err := st.CreateAPIKey(ctx, domain.NewAPIKey{Name: taken.KeyName, Role: domain.RoleAdmin, SecretHash: newSecret()}); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	_, err = st.UseInvite(ctx, taken.CodeHash, newSecret())
	wantConflict("using an invite whose key name was taken", err)
	if found, err := st.FindInvite(ctx, taken.CodeHash); err != nil || found.UsedAt != nil {
		t.Errorf("refused invite: got %+v, %v; want it unused", found, err)
	}

	// Many invites for one name at once, of which one is created.
	var openErrs [8]error
	for i := range openErrs {
		ni := newInvite("crowded")
		wg.Go(func() { _, openErrs[i] = st.CreateInvite(ctx, ni) })
	}
	wg.Wait()
	created = 0
	for _, err := range openErrs {
		if err == nil {
			created++
			continue
		}
		wantConflict("an invite for a name invited at the same time", err)
	}
	if created != 1 {
		t.Errorf("%d open invites for one key name", created)
	}

	unknownTeam, unknownCompany := newInvite("x"), newInvite("y")
	unknownTeam.TeamSlug, unknownCompany.CompanySlug = "no-such-team", prefix+"-nobody"
	for name, ni := range map[string]domain.NewInvite{"team": unknownTeam, "company": unknownCompany} {
		if _, err := st.CreateInvite(ctx, ni); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("invite for an unknown %s: want ErrNotFound, got %v", name, err)
		}
	}
	unknown := domain.HashSecret(prefix)
	_, findErr := st.FindInvite(ctx, unknown)
	_, useErr := st.UseInvite(ctx, unknown, newSecret())
	_, cancelErr := st.CancelInvite(ctx, uuid.New())
	for what, err := range map[string]error{"FindInvite": findErr, "UseInvite": useErr, "CancelInvite": cancelErr} {
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("%s of an unknown invite: want ErrNotFound, got %v", what, err)
		}
	}
}
