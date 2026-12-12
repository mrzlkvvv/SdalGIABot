package postgres

import (
	"context"
	"testing"

	"github.com/mrzlkvvv/SdalGIABot/internal/domain"
)

func TestProviderLeadershipExcludesSameProviderAndReleasesOnCancellation(t *testing.T) {
	store := testStore(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := store.WithProviderLeadership(ctx, domain.Nimro, func(verify func(context.Context) error) error {
		if err := verify(ctx); err != nil {
			return err
		}
		if err := store.WithProviderLeadership(ctx, domain.Nimro, func(func(context.Context) error) error {
			t.Error("second dispatcher acquired the same provider")
			return nil
		}); err != nil {
			return err
		}
		var independent bool
		if err := store.WithProviderLeadership(ctx, "another-provider", func(func(context.Context) error) error {
			independent = true
			return nil
		}); err != nil {
			return err
		}
		if !independent {
			t.Error("another provider was blocked")
		}
		cancel()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var tookOver bool
	if err := store.WithProviderLeadership(t.Context(), domain.Nimro, func(func(context.Context) error) error {
		tookOver = true
		return nil
	}); err != nil || !tookOver {
		t.Fatalf("new dispatcher acquired leadership: %v, error: %v", tookOver, err)
	}
}
