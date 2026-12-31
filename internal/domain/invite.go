package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
)

// InviteLifetime is how long an invite can be used (ADR-0034).
const InviteLifetime = 3 * 24 * time.Hour

var inviteCode = regexp.MustCompile(`^punk_invite_[0-9a-f]{64}$`)

// NewInviteCode returns a new random invite code. RejectSecrets recognises its form.
func NewInviteCode() string {
	var b [32]byte
	_, _ = rand.Read(b[:]) // never fails: crypto/rand aborts the program instead
	return "punk_invite_" + hex.EncodeToString(b[:])
}

// ParseInviteCode returns the hash an invite with the given code is stored
// under, or ErrInvalidInput if it can't be a code. The error leaves the code out.
func ParseInviteCode(code string) (SecretHash, error) {
	if !inviteCode.MatchString(code) {
		return SecretHash{}, fmt.Errorf("this is not a complete invite link: %w", ErrInvalidInput)
	}
	return HashSecret(code), nil
}

// Invite lets whoever has its code create one API key, whose name, role, and
// team were chosen beforehand.
type Invite struct {
	ID          uuid.UUID  `json:"id"`
	KeyName     string     `json:"name"`
	Role        Role       `json:"role"`
	CompanyID   uuid.UUID  `json:"-"`
	CompanySlug string     `json:"company"`
	TeamID      uuid.UUID  `json:"-"`
	TeamSlug    string     `json:"team"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	UsedAt      *time.Time `json:"used_at,omitempty"`
	CanceledAt  *time.Time `json:"canceled_at,omitempty"`
}

// CheckOpen returns ErrConflict, saying why, unless i can be used at now.
func (i Invite) CheckOpen(now time.Time) error {
	switch {
	case i.UsedAt != nil:
		return fmt.Errorf("this invite has already been used: %w", ErrConflict)
	case i.CanceledAt != nil:
		return fmt.Errorf("this invite was canceled: %w", ErrConflict)
	case !now.Before(i.ExpiresAt):
		return fmt.Errorf("this invite has expired: %w", ErrConflict)
	}
	return nil
}

// NewInvite is a validated invite ready to be written to a store.
type NewInvite struct {
	KeyName     string
	Role        Role // never RoleAdmin
	CompanySlug string
	TeamSlug    string
	CodeHash    SecretHash
	ExpiresAt   time.Time
}

// CreatedInvite is a new invite together with its code, which can't be read again.
type CreatedInvite struct {
	Invite Invite `json:"invite"`
	Code   string `json:"code"`
}
