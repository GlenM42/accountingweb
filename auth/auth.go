// Package auth verifies credentials and unwraps the user's data encryption key.
// It is shared by the web login handler and the MCP server.
package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	"accountingweb/crypto"
	"accountingweb/db"

	"golang.org/x/crypto/pbkdf2"
)

// ErrInvalidCredentials is returned for every login failure, so callers
// cannot tell a wrong username from a wrong password.
var ErrInvalidCredentials = errors.New("invalid credentials")

type Session struct {
	UserID   int
	Username string
	DEK      []byte
}

// Login checks username and password and returns the user's id and unwrapped DEK.
func Login(ctx context.Context, username, password string) (*Session, error) {
	user, err := db.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	if !verifyPassword(password, user.PasswordHash) {
		return nil, ErrInvalidCredentials
	}

	secret, err := db.GetUserSecret(ctx, user.ID)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	kek, err := crypto.DeriveKEK(password, secret.SaltB64)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	dek, err := crypto.UnwrapDEK(kek, secret.DEKWrappedB64, secret.DEKIVB64)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	return &Session{UserID: user.ID, Username: user.Username, DEK: dek}, nil
}

// verifyPassword checks a plaintext password against a Django PBKDF2-SHA256 hash.
// Django format: pbkdf2_sha256$<iterations>$<salt>$<hash>
func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}

	iterations, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}

	salt := parts[2]
	storedHash := parts[3]

	derived := pbkdf2.Key([]byte(password), []byte(salt), iterations, 32, sha256.New)
	derivedB64 := base64.StdEncoding.EncodeToString(derived)

	// Constant-time comparison so timing does not reveal how much matched.
	return subtle.ConstantTimeCompare([]byte(derivedB64), []byte(storedHash)) == 1
}
