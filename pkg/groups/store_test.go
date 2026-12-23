package groups_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/skynet2/mattermost-plugin-groups/pkg/groups"
)

const key = "group_backend"

func newAPI(t *testing.T) *plugintest.API {
	api := &plugintest.API{}
	t.Cleanup(func() { api.AssertExpectations(t) })

	return api
}

func stored(memberIDs ...string) []byte {
	return []byte(`{"name":"backend","member_ids":["` + strings.Join(memberIDs, `","`) + `"]}`)
}

func ids(count int) []string {
	out := make([]string, count)
	for i := range out {
		out[i] = fmt.Sprintf("id%d", i)
	}

	return out
}

func dbError() *model.AppError {
	return model.NewAppError("KV", "db.down", nil, "", http.StatusInternalServerError)
}

func TestValidateName_Valid(t *testing.T) {
	for _, name := range []string{"backend", "b", "team-1", "a.b_c", strings.Repeat("a", 64)} {
		t.Run(name, func(t *testing.T) {
			assert.NoError(t, groups.ValidateName(name))
		})
	}
}

func TestValidateName_Invalid(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want error
	}{
		{"empty", "", groups.ErrInvalidName},
		{"upper case", "Backend", groups.ErrInvalidName},
		{"space", "back end", groups.ErrInvalidName},
		{"at sign", "a@b", groups.ErrInvalidName},
		{"non-latin", "бекенд", groups.ErrInvalidName},
		{"starts with a hyphen", "-backend", groups.ErrInvalidName},
		{"ends with a dot", "backend.", groups.ErrInvalidName},
		{"ends with an underscore", "backend_", groups.ErrInvalidName},
		{"too long", strings.Repeat("a", 65), groups.ErrInvalidName},
		{"all", "all", groups.ErrReserved},
		{"channel", "channel", groups.ErrReserved},
		{"here", "here", groups.ErrReserved},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.ErrorIs(t, groups.ValidateName(tc.in), tc.want)
		})
	}
}

func TestStore_Names(t *testing.T) {
	t.Run("reads every page and skips other keys", func(t *testing.T) {
		api := newAPI(t)
		first := make([]string, 200)
		for i := range first {
			first[i] = fmt.Sprintf("group_g%03d", i)
		}
		api.On("KVList", 0, 200).Return(first, nil)
		api.On("KVList", 1, 200).Return([]string{"other", key}, nil)

		names, err := groups.NewStore(api).Names(context.Background())

		require.NoError(t, err)
		assert.Len(t, names, 201)
		assert.Equal(t, "backend", names[0])
	})

	t.Run("database error", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVList", 0, 200).Return(nil, dbError())

		_, err := groups.NewStore(api).Names(context.Background())

		assert.ErrorContains(t, err, "db.down")
	})

	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := groups.NewStore(newAPI(t)).Names(ctx)

		assert.ErrorIs(t, err, context.Canceled)
	})
}

func TestStore_Get(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored("id1", "id2"), nil)

		group, err := groups.NewStore(api).Get(context.Background(), "backend")

		require.NoError(t, err)
		assert.Equal(t, groups.Group{Name: "backend", MemberIDs: []string{"id1", "id2"}}, group)
	})

	t.Run("missing", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(nil, nil)

		_, err := groups.NewStore(api).Get(context.Background(), "backend")

		assert.ErrorIs(t, err, groups.ErrNotFound)
	})

	t.Run("database error", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(nil, dbError())

		_, err := groups.NewStore(api).Get(context.Background(), "backend")

		assert.ErrorContains(t, err, "db.down")
	})

	t.Run("damaged value", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return([]byte("{"), nil)

		_, err := groups.NewStore(api).Get(context.Background(), "backend")

		assert.ErrorContains(t, err, "backend")
	})
}

func TestStore_Create(t *testing.T) {
	t.Run("saves members once each", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVCompareAndSet", key, []byte(nil), stored("id1", "id2")).Return(true, nil)

		group, err := groups.NewStore(api).
			Create(context.Background(), "backend", []string{"id1", "id2", "id1"})

		require.NoError(t, err)
		assert.Equal(t, []string{"id1", "id2"}, group.MemberIDs)
	})

	t.Run("exists", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVCompareAndSet", key, []byte(nil), stored("id1")).Return(false, nil)

		_, err := groups.NewStore(api).Create(context.Background(), "backend", []string{"id1"})

		assert.ErrorIs(t, err, groups.ErrExists)
	})

	t.Run("invalid name", func(t *testing.T) {
		_, err := groups.NewStore(newAPI(t)).Create(context.Background(), "here", []string{"id1"})

		assert.ErrorIs(t, err, groups.ErrReserved)
	})

	t.Run("26 members", func(t *testing.T) {
		_, err := groups.NewStore(newAPI(t)).Create(context.Background(), "backend", ids(26))

		assert.ErrorIs(t, err, groups.ErrTooMany)
	})

	t.Run("25 members", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVCompareAndSet", key, []byte(nil), stored(ids(25)...)).Return(true, nil)

		_, err := groups.NewStore(api).Create(context.Background(), "backend", ids(25))

		assert.NoError(t, err)
	})
}

func TestStore_Add(t *testing.T) {
	t.Run("keeps a change made at the same time", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored("id1"), nil).Once()
		api.On("KVCompareAndSet", key, stored("id1"), stored("id1", "id3")).Return(false, nil).Once()
		api.On("KVGet", key).Return(stored("id1", "id2"), nil).Once()
		api.On("KVCompareAndSet", key, stored("id1", "id2"), stored("id1", "id2", "id3")).
			Return(true, nil).
			Once()

		group, err := groups.NewStore(api).Add(context.Background(), "backend", []string{"id3"})

		require.NoError(t, err)
		assert.Equal(t, []string{"id1", "id2", "id3"}, group.MemberIDs)
	})

	t.Run("gives up after repeated conflicts", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored("id1"), nil).Times(5)
		api.On("KVCompareAndSet", key, stored("id1"), stored("id1", "id2")).Return(false, nil).Times(5)

		_, err := groups.NewStore(api).Add(context.Background(), "backend", []string{"id2"})

		assert.ErrorIs(t, err, groups.ErrConflict)
	})

	t.Run("nothing to write when already a member", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored("id1"), nil)

		_, err := groups.NewStore(api).Add(context.Background(), "backend", []string{"id1"})

		assert.NoError(t, err)
	})

	t.Run("over the limit", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored(ids(25)...), nil)

		_, err := groups.NewStore(api).Add(context.Background(), "backend", []string{"new"})

		assert.ErrorIs(t, err, groups.ErrTooMany)
	})

	t.Run("missing group", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(nil, nil)

		_, err := groups.NewStore(api).Add(context.Background(), "backend", []string{"id1"})

		assert.ErrorIs(t, err, groups.ErrNotFound)
	})
}

func TestStore_Remove(t *testing.T) {
	t.Run("removes", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored("id1", "id2"), nil)
		api.On("KVCompareAndSet", key, stored("id1", "id2"), stored("id2")).Return(true, nil)

		group, err := groups.NewStore(api).Remove(context.Background(), "backend", []string{"id1"})

		require.NoError(t, err)
		assert.Equal(t, []string{"id2"}, group.MemberIDs)
	})

	t.Run("last member", func(t *testing.T) {
		api := newAPI(t)
		empty := []byte(`{"name":"backend","member_ids":[]}`)
		api.On("KVGet", key).Return(stored("id1"), nil)
		api.On("KVCompareAndSet", key, stored("id1"), empty).Return(true, nil)

		group, err := groups.NewStore(api).Remove(context.Background(), "backend", []string{"id1"})

		require.NoError(t, err)
		assert.Empty(t, group.MemberIDs)
	})
}

func TestStore_Delete(t *testing.T) {
	t.Run("deletes", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored("id1"), nil)
		api.On("KVCompareAndDelete", key, stored("id1")).Return(true, nil)

		assert.NoError(t, groups.NewStore(api).Delete(context.Background(), "backend"))
	})

	t.Run("deletes the changed group after a conflict", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(stored("id1"), nil).Once()
		api.On("KVCompareAndDelete", key, stored("id1")).Return(false, nil).Once()
		api.On("KVGet", key).Return(stored("id2"), nil).Once()
		api.On("KVCompareAndDelete", key, stored("id2")).Return(true, nil).Once()

		assert.NoError(t, groups.NewStore(api).Delete(context.Background(), "backend"))
	})

	t.Run("missing", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return(nil, nil)

		assert.ErrorIs(t, groups.NewStore(api).Delete(context.Background(), "backend"), groups.ErrNotFound)
	})

	t.Run("damaged value can still be deleted", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVGet", key).Return([]byte("{"), nil)
		api.On("KVCompareAndDelete", key, []byte("{")).Return(true, nil)

		assert.NoError(t, groups.NewStore(api).Delete(context.Background(), "backend"))
	})
}
