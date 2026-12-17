package item_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/modules/item"
	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"
)

type fakeRepo struct {
	row      item.Item
	err      error
	lastList item.ListRequest
	calls    int
}

func (f *fakeRepo) Create(_ context.Context, i item.Item) (item.Item, error) {
	f.row = i
	f.calls++
	return i, f.err
}
func (f *fakeRepo) Get(context.Context, uuid.UUID) (item.Item, error) { f.calls++; return f.row, f.err }
func (f *fakeRepo) Update(_ context.Context, _ uuid.UUID, p item.UpdateRequest) (item.Item, error) {
	f.calls++
	if p.Name != nil {
		f.row.Name = *p.Name
	}
	if p.Description != nil {
		f.row.Description = *p.Description
	}
	if p.Active != nil {
		f.row.Active = *p.Active
	}
	return f.row, f.err
}
func (f *fakeRepo) Delete(context.Context, uuid.UUID) error { f.calls++; return f.err }
func (f *fakeRepo) List(_ context.Context, p item.ListRequest) ([]item.Item, int64, error) {
	f.lastList = p
	return nil, 0, f.err
}

func TestCreateNormalizationAndErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		req     item.CreateRequest
		repoErr error
		want    apperrors.ErrorType
	}{
		{name: "empty name", req: item.CreateRequest{Name: "   "}, want: apperrors.TypeValidation},
		{name: "database uniqueness", req: item.CreateRequest{Name: "test"}, repoErr: item.ErrNameExists, want: apperrors.TypeConflict},
		{name: "unexpected error", req: item.CreateRequest{Name: "test"}, repoErr: errors.New("secret database details"), want: apperrors.TypeInternal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRepo{err: tc.repoErr}
			_, err := item.NewService(f).Create(context.Background(), tc.req)
			var e *apperrors.AppError
			require.ErrorAs(t, err, &e)
			require.Equal(t, tc.want, e.Type)
		})
	}
	f := &fakeRepo{}
	out, err := item.NewService(f).Create(context.Background(), item.CreateRequest{Name: "  Sample  "})
	require.NoError(t, err)
	require.Equal(t, "Sample", out.Name)
	require.True(t, out.Active)
	require.Equal(t, uuid.Version(7), f.row.ID.Version())
}
func TestPartialUpdatePreservesFalseAndEmpty(t *testing.T) {
	f := &fakeRepo{row: item.Item{Name: "original", Description: "old", Active: true}}
	svc := item.NewService(f)
	empty := ""
	no := false
	got, err := svc.Update(context.Background(), uuid.NewString(), item.UpdateRequest{Description: &empty, Active: &no})
	require.NoError(t, err)
	require.False(t, got.Active)
	require.Empty(t, got.Description)
	require.Equal(t, "original", got.Name)
	_, err = svc.Update(context.Background(), uuid.NewString(), item.UpdateRequest{})
	require.Error(t, err)
	blank := "  "
	_, err = svc.Update(context.Background(), uuid.NewString(), item.UpdateRequest{Name: &blank})
	require.Error(t, err)
}
func TestInvalidIDAndNotFound(t *testing.T) {
	f := &fakeRepo{}
	svc := item.NewService(f)
	_, err := svc.Get(context.Background(), "invalid")
	var e *apperrors.AppError
	require.ErrorAs(t, err, &e)
	require.Equal(t, apperrors.TypeNotFound, e.Type)
	require.Zero(t, f.calls)
	f.err = item.ErrNotFound
	require.Error(t, svc.Delete(context.Background(), uuid.NewString()))
}
func TestListDefaultsAndEmptyArray(t *testing.T) {
	f := &fakeRepo{}
	req := item.ListRequest{}
	req.Page = -1
	req.Limit = 1000
	req.SortBy = "name; DROP TABLE items"
	req.SortDir = "ASC"
	result, err := item.NewService(f).List(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, result.Items)
	require.Equal(t, 1, f.lastList.Page)
	require.Equal(t, 100, f.lastList.Limit)
	require.Equal(t, "created_at", f.lastList.SortBy)
	require.Equal(t, "asc", f.lastList.SortDir)
}
