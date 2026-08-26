package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

func HashPassword(password string) (string, error) {
	if len(password) < 10 {
		return "", fmt.Errorf("password must contain at least 10 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	digest := derive([]byte(password), salt)
	return "v1$" + base64.RawURLEncoding.EncodeToString(salt) + "$" + hex.EncodeToString(digest), nil
}

func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "v1" {
		return false
	}
	salt, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	actual := derive([]byte(password), salt)
	return len(actual) == len(expected) && subtle.ConstantTimeCompare(actual, expected) == 1
}

func derive(password, salt []byte) []byte {
	state := append(append([]byte{}, salt...), password...)
	sum := sha256.Sum256(state)
	for i := 0; i < 12000; i++ {
		round := sha256.New()
		round.Write(sum[:])
		round.Write(password)
		round.Write(salt)
		copy(sum[:], round.Sum(nil))
	}
	return sum[:]
}
