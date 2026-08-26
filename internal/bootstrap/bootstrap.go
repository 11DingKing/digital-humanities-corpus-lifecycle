package bootstrap

import (
	"context"
	"errors"
	"fmt"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
)

type Account struct {
	Email, Name string
	Role        domain.Role
}

var DefaultAccounts = []Account{{"archivist@example.test", "Archive Steward", domain.RoleArchivist}, {"researcher@example.test", "Literary Researcher", domain.RoleResearcher}, {"annotator@example.test", "Corpus Annotator", domain.RoleAnnotator}, {"ethics@example.test", "Ethics Reviewer", domain.RoleEthicsReviewer}}

func EnsureAccounts(ctx context.Context, identity *service.IdentityService, password string) error {
	for _, account := range DefaultAccounts {
		_, err := identity.Register(ctx, account.Email, account.Name, password, account.Role)
		if err != nil && !apperr.IsCode(err, apperr.CodeConflict) {
			return fmt.Errorf("bootstrap %s: %w", account.Email, err)
		}
	}
	return nil
}
func IsExpectedConflict(err error) bool {
	return errors.Is(err, nil) || apperr.IsCode(err, apperr.CodeConflict)
}
