package auth_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/modules/user"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

func TestSeedAccountIsInsertOnlyAndCanLogin(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	address := email()
	req := user.CreateUserRequest{Name: " admin ", Email: " " + address + " ", Password: testPassword}
	repo := user.NewSeedRepository(h.pool)
	created, err := user.SeedInitialUser(ctx, repo, req)
	require.NoError(t, err)
	require.True(t, created)
	original, err := user.NewRepository(h.pool).GetByEmail(ctx, address)
	require.NoError(t, err)
	require.Equal(t, "admin", original.Name)
	require.Equal(t, address, original.Email)
	require.NotEqual(t, testPassword, original.PasswordHash)
	require.NoError(t, security.ComparePassword(original.PasswordHash, testPassword))
	access, _ := h.login(t, address)
	status, _ := h.request("GET", "/api/v1/me", "", access)
	require.Equal(t, 200, status)
	req.Name = "changed"
	req.Password = "a-different-seed-password!"
	created, err = user.SeedInitialUser(ctx, repo, req)
	require.NoError(t, err)
	require.False(t, created)
	current, err := user.NewRepository(h.pool).GetByID(ctx, original.ID)
	require.NoError(t, err)
	require.Equal(t, original.Name, current.Name)
	require.Equal(t, original.PasswordHash, current.PasswordHash)
	require.Equal(t, original.UpdatedAt, current.UpdatedAt)
	h.login(t, address) // The original password still works.
	require.NoError(t, user.NewRepository(h.pool).SoftDelete(ctx, original.ID))
	created, err = user.SeedInitialUser(ctx, repo, req)
	require.NoError(t, err)
	require.False(t, created)
	_, err = user.NewRepository(h.pool).GetByEmail(ctx, address)
	require.ErrorIs(t, err, user.ErrNotFound)
	var total int
	require.NoError(t, h.pool.QueryRow(ctx, "SELECT count(*) FROM users WHERE email=$1", address).Scan(&total))
	require.Equal(t, 1, total)
}
func TestConcurrentSeedCreatesOnlyOneAccount(t *testing.T) {
	h := setup(t)
	req := user.CreateUserRequest{Name: "admin", Email: email(), Password: testPassword}
	var wg sync.WaitGroup
	results := make(chan bool, 4)
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			created, err := user.SeedInitialUser(context.Background(), user.NewSeedRepository(h.pool), req)
			results <- created
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	n := 0
	for created := range results {
		if created {
			n++
		}
	}
	require.Equal(t, 1, n)
	var total int
	require.NoError(t, h.pool.QueryRow(context.Background(), "SELECT count(*) FROM users WHERE email=$1", req.Email).Scan(&total))
	require.Equal(t, 1, total)
}
func TestSeedRejectsInvalidCredentials(t *testing.T) {
	h := setup(t)
	created, err := user.SeedInitialUser(context.Background(), user.NewSeedRepository(h.pool), user.CreateUserRequest{Name: "admin", Email: email(), Password: "short"})
	require.Error(t, err)
	require.False(t, created)
	var total int
	require.NoError(t, h.pool.QueryRow(context.Background(), "SELECT count(*) FROM users").Scan(&total))
	require.Zero(t, total)
}
