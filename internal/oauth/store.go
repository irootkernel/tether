package oauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"tether/internal/config"
)

// AccessTokenRecord stores only the SHA-256 digest and expiry of an issued Bearer token.
type AccessTokenRecord struct {
	TokenSHA256 string `json:"token_sha256"`
	ExpiresAt   string `json:"expires_at"`
	IssuedAt    string `json:"issued_at"`
}

// ClientRecord is persisted in <TETHER_HOME>/oauth/client.json (mode 0600) with zero plaintext secrets.
type ClientRecord struct {
	ClientID           string              `json:"client_id"`
	ClientSecretSHA256 string              `json:"client_secret_sha256"`
	RedirectURI        string              `json:"redirect_uri"`
	CreatedAt          string              `json:"created_at"`
	PairingExpiresAt   string              `json:"pairing_expires_at,omitempty"`
	PairingCodeSHA256  string              `json:"pairing_code_sha256,omitempty"`
	PairingFailures    int                 `json:"pairing_failures,omitempty"`
	RefreshTokenSHA256 string              `json:"refresh_token_sha256,omitempty"`
	AccessTokens       []AccessTokenRecord `json:"access_tokens,omitempty"`
}

// ClientStore manages <TETHER_HOME>/oauth/client.json with stat-validated in-memory caching and write-through updates.
type ClientStore struct {
	mu      sync.Mutex
	home    string
	cached  ClientRecord
	exists  bool
	modTime time.Time
	size    int64
	loaded  bool
}

// NewClientStore creates a stat-cached repository over <TETHER_HOME>/oauth/client.json.
func NewClientStore(home string) *ClientStore {
	return &ClientStore{home: home}
}

// LoadReadOnly returns the persisted ClientRecord without creating directories, serving from memory when (ModTime, Size) match.
func (s *ClientStore) LoadReadOnly() (ClientRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p := config.OAuthClientPath(s.home)
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.cached = ClientRecord{}
			s.exists = false
			s.modTime = time.Time{}
			s.size = 0
			s.loaded = true
			return ClientRecord{}, false, nil
		}
		return ClientRecord{}, false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return ClientRecord{}, false, fmt.Errorf("oauth client file %s must be a non-symlink regular file", p)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return ClientRecord{}, false, fmt.Errorf("oauth client file %s has insecure permissions %04o (expected 0600)", p, fi.Mode().Perm())
	}

	if s.loaded && s.exists && fi.ModTime().Equal(s.modTime) && fi.Size() == s.size {
		return cloneClientRecord(s.cached), true, nil
	}

	raw, err := os.ReadFile(p)
	if err != nil {
		return ClientRecord{}, false, err
	}
	var rec ClientRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return ClientRecord{}, true, fmt.Errorf("invalid oauth client.json: %w", err)
	}
	s.cached = cloneClientRecord(rec)
	s.exists = true
	s.modTime = fi.ModTime()
	s.size = fi.Size()
	s.loaded = true
	return rec, true, nil
}

// Save atomically persists rec to <TETHER_HOME>/oauth/client.json (mode 0600) and updates the in-memory cache write-through.
func (s *ClientStore) Save(rec ClientRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := config.EnsureHomeDirs(s.home, "oauth"); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	p := config.OAuthClientPath(s.home)
	if err := config.WriteFileAtomic0600(p, append(raw, '\n')); err != nil {
		return err
	}
	if fi, err := os.Lstat(p); err == nil {
		s.cached = cloneClientRecord(rec)
		s.exists = true
		s.modTime = fi.ModTime()
		s.size = fi.Size()
		s.loaded = true
	} else {
		s.loaded = false
	}
	return nil
}

func cloneClientRecord(in ClientRecord) ClientRecord {
	out := in
	if len(in.AccessTokens) > 0 {
		out.AccessTokens = make([]AccessTokenRecord, len(in.AccessTokens))
		copy(out.AccessTokens, in.AccessTokens)
	}
	return out
}
