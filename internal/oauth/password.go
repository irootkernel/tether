package oauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tether/internal/config"
)

const (
	MinPairingPasswordRunes = 12
	MaxPairingPasswordBytes = 256
	PBKDF2Iterations        = 210000
	PBKDF2SaltBytes         = 16
	PBKDF2KeyBytes          = 32
)

// PasswordRecord stores the salted PBKDF2-HMAC-SHA256 derived verifier in <TETHER_HOME>/oauth/password.json (mode 0600).
type PasswordRecord struct {
	KDF           string `json:"kdf"`
	Iterations    int    `json:"iterations"`
	SaltB64       string `json:"salt_b64"`
	DerivedKeyB64 string `json:"derived_key_b64"`
	UpdatedAt     string `json:"updated_at"`
}

// ValidatePairingPassword enforces >= 12 characters containing uppercase, lowercase, digit, and special characters.
func ValidatePairingPassword(pw string) error {
	if len(pw) > MaxPairingPasswordBytes {
		return fmt.Errorf("password exceeds maximum length of %d bytes", MaxPairingPasswordBytes)
	}
	if utf8.RuneCountInString(pw) < MinPairingPasswordRunes {
		return fmt.Errorf("password must be at least %d characters long and include uppercase, lowercase, digit, and special characters", MinPairingPasswordRunes)
	}

	var (
		hasUpper   bool
		hasLower   bool
		hasDigit   bool
		hasSpecial bool
	)
	for _, r := range pw {
		if r < 32 || r == 127 || unicode.IsControl(r) {
			return errors.New("password must not contain control characters")
		}
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case !unicode.IsSpace(r):
			hasSpecial = true
		}
	}

	var missing []string
	if !hasUpper {
		missing = append(missing, "uppercase letter")
	}
	if !hasLower {
		missing = append(missing, "lowercase letter")
	}
	if !hasDigit {
		missing = append(missing, "digit")
	}
	if !hasSpecial {
		missing = append(missing, "special character")
	}
	if len(missing) > 0 {
		return fmt.Errorf("password must include at least one %s (min %d characters)", strings.Join(missing, ", "), MinPairingPasswordRunes)
	}
	return nil
}

// DerivePBKDF2SHA256 computes a 32-byte RFC 2898 PBKDF2-HMAC-SHA256 derived key without external dependencies.
func DerivePBKDF2SHA256(password string, salt []byte, iterations int) []byte {
	if iterations < 1 {
		iterations = PBKDF2Iterations
	}
	prf := hmac.New(sha256.New, []byte(password))
	_, _ = prf.Write(salt)
	_, _ = prf.Write([]byte{0, 0, 0, 1}) // Block 1 (big-endian uint32) for 32-byte SHA-256 output
	u := prf.Sum(nil)

	dk := make([]byte, sha256.Size)
	copy(dk, u)

	for i := 2; i <= iterations; i++ {
		prf.Reset()
		_, _ = prf.Write(u)
		u = prf.Sum(u[:0])
		for j := range dk {
			dk[j] ^= u[j]
		}
	}
	return dk
}

// ComputeChallengeProof computes Base64(HMAC-SHA256(derivedKey, nonce + ":" + clientID + ":" + codeChallenge)), matching WebCrypto.
func ComputeChallengeProof(derivedKey []byte, nonce, clientID, codeChallenge string) string {
	mac := hmac.New(sha256.New, derivedKey)
	_, _ = mac.Write([]byte(nonce + ":" + clientID + ":" + codeChallenge))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// SavePairingPassword validates password complexity, derives a salted PBKDF2-HMAC-SHA256 key, and saves 0600 oauth/password.json.
func SavePairingPassword(home, password string, now time.Time) (PasswordRecord, error) {
	if err := ValidatePairingPassword(password); err != nil {
		return PasswordRecord{}, err
	}
	if err := config.EnsureHomeDirs(home, "oauth"); err != nil {
		return PasswordRecord{}, err
	}
	salt := make([]byte, PBKDF2SaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return PasswordRecord{}, err
	}
	if now.IsZero() {
		now = time.Now()
	}
	dk := DerivePBKDF2SHA256(password, salt, PBKDF2Iterations)
	rec := PasswordRecord{
		KDF:           "pbkdf2-hmac-sha256",
		Iterations:    PBKDF2Iterations,
		SaltB64:       base64.StdEncoding.EncodeToString(salt),
		DerivedKeyB64: base64.StdEncoding.EncodeToString(dk),
		UpdatedAt:     now.In(time.Local).Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return PasswordRecord{}, err
	}
	if err := config.WriteFileAtomic0600(config.OAuthPasswordPath(home), append(raw, '\n')); err != nil {
		return PasswordRecord{}, err
	}
	return rec, nil
}

// LoadPairingPasswordReadOnly loads <TETHER_HOME>/oauth/password.json without mutating disk.
func LoadPairingPasswordReadOnly(home string) (PasswordRecord, bool, error) {
	p := config.OAuthPasswordPath(home)
	fi, err := os.Lstat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return PasswordRecord{}, false, nil
		}
		return PasswordRecord{}, false, err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return PasswordRecord{}, false, fmt.Errorf("oauth password file %s must be a non-symlink regular file", p)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return PasswordRecord{}, false, fmt.Errorf("oauth password file %s has insecure permissions %04o (expected 0600)", p, fi.Mode().Perm())
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return PasswordRecord{}, false, err
	}
	var rec PasswordRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return PasswordRecord{}, true, fmt.Errorf("invalid oauth password.json: %w", err)
	}
	if rec.Iterations < 1000 || rec.SaltB64 == "" || rec.DerivedKeyB64 == "" {
		return PasswordRecord{}, true, errors.New("oauth password.json is missing required KDF parameters")
	}
	return rec, true, nil
}

// HasPairingPassword reports whether a valid 0600 pairing password verifier is configured in home.
func HasPairingPassword(home string) bool {
	_, ok, err := LoadPairingPasswordReadOnly(home)
	return err == nil && ok
}
