package auth_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/modules/auth"
	"github.com/yourorg/presentation-slot-management/internal/modules/user"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/database"
)

type delayedProfileRepo struct {
	user.Repository
	read    chan struct{}
	release chan struct{}
	once    sync.Once
}

func (r *delayedProfileRepo) GetByID(ctx context.Context, id uuid.UUID) (user.User, error) {
	u, err := r.Repository.GetByID(ctx, id)
	r.once.Do(func() { close(r.read); <-r.release })
	return u, err
}
func TestProfileCacheDoesNotResurrectAfterUpdate(t *testing.T) {
	h := setup(t)
	id := h.register(t, email())
	ctx := context.Background()
	c, err := cache.NewCache(ctx, config.RedisConfig{Addr: os.Getenv("TEST_REDIS_ADDR"), KeyPrefix: "profile-regression:" + id})
	require.NoError(t, err)
	defer c.Close()
	defer c.Del(ctx, "auth:profile:v3:"+id, "auth:profile:v3:"+id+":generation")
	pc := auth.NewProfileCache(c, time.Minute)
	base := user.NewRepository(h.pool)
	delayed := &delayedProfileRepo{Repository: base, read: make(chan struct{}), release: make(chan struct{})}
	tx := database.NewTxManager(h.pool)
	svc := auth.NewService(nil, delayed, tx, nil, nil, pc, slog.New(slog.NewTextHandler(io.Discard, nil)), *h.cfg)
	done := make(chan error, 1)
	go func() { _, e := svc.Profile(ctx, id); done <- e }()
	<-delayed.read
	newName := "New persisted name"
	_, err = user.NewService(base, tx, pc).UpdateUser(ctx, id, user.UpdateUserRequest{Name: &newName})
	require.NoError(t, err)
	close(delayed.release)
	require.NoError(t, <-done)
	profile, err := svc.Profile(ctx, id)
	require.NoError(t, err)
	require.Equal(t, newName, profile.Name)
	row, err := base.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.Equal(t, newName, row.Name)

}
