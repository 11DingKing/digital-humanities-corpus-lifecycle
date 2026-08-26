package auth_test

import (
	"strings"
	"testing"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/auth"
)

func TestPasswordRoundTrip(t *testing.T) {
	hash, err := auth.HashPassword("a-long-research-password")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(hash, "a-long-research-password") {
		t.Fatal("hash leaked password")
	}
	if !strings.HasPrefix(hash, "v1$") {
		t.Fatalf("unexpected format %q", hash)
	}
	if !auth.VerifyPassword(hash, "a-long-research-password") {
		t.Fatal("correct password rejected")
	}
	if auth.VerifyPassword(hash, "different-password") {
		t.Fatal("incorrect password accepted")
	}
}

func TestPasswordHashesUseIndependentSalt(t *testing.T) {
	first, err := auth.HashPassword("a-long-research-password")
	if err != nil {
		t.Fatal(err)
	}
	second, err := auth.HashPassword("a-long-research-password")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("equal passwords should receive distinct salts")
	}
	if !auth.VerifyPassword(first, "a-long-research-password") || !auth.VerifyPassword(second, "a-long-research-password") {
		t.Fatal("salted hash does not verify")
	}
}

func TestPasswordPolicy(t *testing.T) {
	for _, password := range []string{"", "short", "123456789"} {
		t.Run(password, func(t *testing.T) {
			if _, err := auth.HashPassword(password); err == nil {
				t.Fatalf("weak password %q accepted", password)
			}
		})
	}
	if _, err := auth.HashPassword("1234567890"); err != nil {
		t.Fatalf("ten character password rejected: %v", err)
	}
}

func TestMalformedPasswordHashesAreRejected(t *testing.T) {
	values := []string{"", "v1", "v1$onlysalt", "v2$YWJj$00", "v1$%%%$00", "v1$YWJj$zzzz", "v1$YWJj$00"}
	for _, value := range values {
		t.Run(value, func(t *testing.T) {
			if auth.VerifyPassword(value, "a-long-research-password") {
				t.Fatalf("malformed hash %q verified", value)
			}
		})
	}
}

func TestSessionTokensAreRandomAndHashStable(t *testing.T) {
	plainA, hashA, err := auth.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	plainB, hashB, err := auth.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if plainA == plainB || hashA == hashB {
		t.Fatal("tokens should be independently random")
	}
	if hashA != auth.HashToken(plainA) || hashB != auth.HashToken(plainB) {
		t.Fatal("returned token hash is inconsistent")
	}
	if strings.Contains(hashA, plainA) || strings.Contains(hashB, plainB) {
		t.Fatal("token hash contains plaintext")
	}
	if len(hashA) != 64 || len(hashB) != 64 {
		t.Fatalf("unexpected SHA-256 lengths %d %d", len(hashA), len(hashB))
	}
}

func TestTokenHashChangesWithEveryByte(t *testing.T) {
	base := auth.HashToken("research-token")
	variants := []string{"Research-token", "research-token ", "research-tokeN", "research-token\n"}
	for _, variant := range variants {
		if got := auth.HashToken(variant); got == base {
			t.Fatalf("variant %q produced the same hash", variant)
		}
	}
}
