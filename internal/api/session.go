package api

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"time"

	"github.com/vss-island/punk-records/internal/domain"
)

// A session keeps a browser signed in to /facts (ADR-0040). Its cookie opens
// only the routes registered with readRoute.
const (
	sessionCookie   = "punk_session"
	sessionLifetime = 7 * 24 * time.Hour
)

// session is what the cookie says: the hash of the key that signed in, which is
// zero for PUNK_API_KEY, and when it ends. A hash can't be used as a key.
type session struct {
	key     domain.SecretHash
	expires time.Time
}

const sessionPayloadBytes = 8 + sha256.Size

// deriveSessionKey returns the key that signs sessions. It is slow to
// calculate, so that nobody can use their own cookie to guess a weak PUNK_API_KEY.
func deriveSessionKey(apiKey string) ([]byte, error) {
	return pbkdf2.Key(sha256.New, apiKey, []byte("punk-records session v1"), 600_000, sha256.Size)
}

func (s *Server) signSession(in session) (string, error) {
	payload := binary.BigEndian.AppendUint64(nil, uint64(in.expires.Unix()))
	payload = append(payload, in.key[:]...)
	mac, err := s.sessionMAC(payload)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(append(payload, mac...)), nil
}

func (s *Server) sessionMAC(payload []byte) ([]byte, error) {
	key, err := s.sessionKey()
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(payload)
	return mac.Sum(nil), nil
}

// readSession returns the session in the request's cookie, or ErrUnauthorized
// if there is none that punkd signed and that still lasts.
func (s *Server) readSession(r *http.Request) (session, error) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return session{}, domain.ErrUnauthorized
	}
	raw, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(raw) != sessionPayloadBytes+sha256.Size {
		return session{}, domain.ErrUnauthorized
	}
	payload, sent := raw[:sessionPayloadBytes], raw[sessionPayloadBytes:]
	want, err := s.sessionMAC(payload)
	if err != nil {
		return session{}, err
	}
	if !hmac.Equal(sent, want) {
		return session{}, domain.ErrUnauthorized
	}
	out := session{
		key:     domain.SecretHash(payload[8:]),
		expires: time.Unix(int64(binary.BigEndian.Uint64(payload)), 0),
	}
	if !time.Now().Before(out.expires) {
		return session{}, domain.ErrUnauthorized
	}
	return out, nil
}

// authenticateReader identifies the caller by its bearer token or, without
// one, by its session.
func (s *Server) authenticateReader(r *http.Request) (domain.Principal, error) {
	if s.apiKey == "" || r.Header.Get("Authorization") != "" {
		return s.authenticate(r)
	}
	in, err := s.readSession(r)
	if err != nil {
		return domain.Principal{}, err
	}
	if in.key == (domain.SecretHash{}) {
		return domain.RootPrincipal(), nil
	}
	return s.svc.AuthenticateHash(r.Context(), in.key)
}

type sessionResponse struct {
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

// setSessionCookie has no Path, so browsers send the cookie only to paths
// beside this one, and never to /mcp. That also works behind a proxy that
// serves punkd under a path of its own.
func setSessionCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) handleSignIn(w http.ResponseWriter, r *http.Request) error {
	if err := s.checkAuthOn(); err != nil {
		return err
	}
	in := session{expires: time.Now().Add(sessionLifetime).Truncate(time.Second)}
	if PrincipalFromContext(r.Context()) != domain.RootPrincipal() {
		token, _ := bearerToken(r)
		in.key = domain.HashSecret(token)
	}
	value, err := s.signSession(in)
	if err != nil {
		return err
	}
	setSessionCookie(w, value, int(sessionLifetime.Seconds()))
	writeJSON(w, http.StatusCreated, sessionResponse{ExpiresAt: &in.expires})
	return nil
}

// handleGetSession says when the caller's session ends, if it has one.
func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) error {
	var out sessionResponse
	if s.apiKey != "" && r.Header.Get("Authorization") == "" {
		in, err := s.readSession(r)
		if err != nil {
			return err
		}
		out.ExpiresAt = &in.expires
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) handleSignOut(w http.ResponseWriter, _ *http.Request) error {
	setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
