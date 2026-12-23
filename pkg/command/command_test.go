package command_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/skynet2/mattermost-plugin-groups/pkg/command"
	"github.com/skynet2/mattermost-plugin-groups/pkg/groups"
)

const (
	callerID = "caller"
	key      = "group_backend"
)

var (
	anna = &model.User{Id: "id-anna", Username: "anna"}
	oleh = &model.User{Id: "id-oleh", Username: "oleh"}
	ivan = &model.User{Id: "id-ivan", Username: "ivan", DeleteAt: 1}

	annaOnly    = []byte(`{"name":"backend","member_ids":["id-anna"]}`)
	annaAndOleh = []byte(`{"name":"backend","member_ids":["id-anna","id-oleh"]}`)
)

func newAPI(t *testing.T) *plugintest.API {
	api := &plugintest.API{}
	t.Cleanup(func() { api.AssertExpectations(t) })

	return api
}

func newAdminAPI(t *testing.T) *plugintest.API {
	api := newAPI(t)
	api.On("HasPermissionTo", callerID, model.PermissionManageSystem).Return(true)

	return api
}

func execute(api *plugintest.API, text string) string {
	return command.NewHandler(groups.NewStore(api), api, api).Execute(context.Background(), callerID, text)
}

func appError(status int) *model.AppError {
	return model.NewAppError("test", "test.error", nil, "", status)
}

func TestExecute_Create(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"plain", "/groups create backend @anna @oleh"},
		{"at sign and capitals", "/groups create @Backend @Anna @OLEH"},
		{"commas", "/groups create backend @anna, @oleh"},
		{"no at signs", "/groups create backend anna oleh"},
		{"extra spaces", "/groups   create  backend   @anna  @oleh "},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := newAdminAPI(t)
			api.On("GetUserByUsername", "backend").Return(nil, appError(http.StatusNotFound))
			api.On("GetUsersByUsernames", []string{"anna", "oleh"}).Return([]*model.User{oleh, anna}, nil)
			api.On("KVCompareAndSet", key, []byte(nil), annaAndOleh).Return(true, nil)
			api.On("GetUsersByIds", []string{"id-anna", "id-oleh"}).Return([]*model.User{oleh, anna}, nil)

			got := execute(api, tc.in)

			assert.Equal(t, "Created `@backend`. Members: `@anna` `@oleh`", got)
		})
	}
}

func TestExecute_CreateRejected(t *testing.T) {
	t.Run("name is a username", func(t *testing.T) {
		api := newAdminAPI(t)
		api.On("GetUserByUsername", "anna").Return(anna, nil)

		assert.Contains(
			t,
			execute(api, "/groups create anna @oleh"),
			"There is already a user called `@anna`",
		)
	})

	t.Run("reserved name", func(t *testing.T) {
		got := execute(newAdminAPI(t), "/groups create here @oleh")

		assert.Contains(t, got, "`@here` already has a meaning in Mattermost")
	})

	t.Run("name that cannot be mentioned", func(t *testing.T) {
		got := execute(newAdminAPI(t), "/groups create back! @oleh")

		assert.Contains(t, got, "`back!` cannot be used as a mention")
	})

	t.Run("unknown user", func(t *testing.T) {
		api := newAdminAPI(t)
		api.On("GetUserByUsername", "backend").Return(nil, appError(http.StatusNotFound))
		api.On("GetUsersByUsernames", []string{"anna", "nobody"}).Return([]*model.User{anna}, nil)

		assert.Contains(t, execute(api, "/groups create backend @anna @nobody"), "No such user: `@nobody`")
	})

	t.Run("group exists", func(t *testing.T) {
		api := newAdminAPI(t)
		api.On("GetUserByUsername", "backend").Return(nil, appError(http.StatusNotFound))
		api.On("GetUsersByUsernames", []string{"anna"}).Return([]*model.User{anna}, nil)
		api.On("KVCompareAndSet", key, []byte(nil), annaOnly).Return(false, nil)

		assert.Contains(t, execute(api, "/groups create backend @anna"), "`@backend` already exists")
	})

	t.Run("no users", func(t *testing.T) {
		assert.Contains(t, execute(newAdminAPI(t), "/groups create backend"), "Usage: `/groups create")
	})
}

func TestExecute_Add(t *testing.T) {
	api := newAdminAPI(t)
	api.On("GetUsersByUsernames", []string{"oleh"}).Return([]*model.User{oleh}, nil)
	api.On("KVGet", key).Return(annaOnly, nil)
	api.On("KVCompareAndSet", key, annaOnly, annaAndOleh).Return(true, nil)
	api.On("GetUsersByIds", []string{"id-anna", "id-oleh"}).Return([]*model.User{anna, oleh}, nil)

	assert.Equal(t, "Updated `@backend`. Members: `@anna` `@oleh`", execute(api, "/groups add backend @oleh"))
}

func TestExecute_AddRejected(t *testing.T) {
	t.Run("missing group", func(t *testing.T) {
		api := newAdminAPI(t)
		api.On("GetUsersByUsernames", []string{"oleh"}).Return([]*model.User{oleh}, nil)
		api.On("KVGet", key).Return(nil, nil)

		assert.Contains(t, execute(api, "/groups add backend @oleh"), "There is no group `@backend`")
	})

	t.Run("full group", func(t *testing.T) {
		full := []byte(`{"name":"backend","member_ids":[` +
			`"1","2","3","4","5","6","7","8","9","10","11","12","13",` +
			`"14","15","16","17","18","19","20","21","22","23","24","25"]}`)
		api := newAdminAPI(t)
		api.On("GetUsersByUsernames", []string{"oleh"}).Return([]*model.User{oleh}, nil)
		api.On("KVGet", key).Return(full, nil)

		assert.Contains(t, execute(api, "/groups add backend @oleh"), "at most 25 members")
	})
}

func TestExecute_Remove(t *testing.T) {
	api := newAdminAPI(t)
	api.On("GetUsersByUsernames", []string{"oleh"}).Return([]*model.User{oleh}, nil)
	api.On("KVGet", key).Return(annaAndOleh, nil)
	api.On("KVCompareAndSet", key, annaAndOleh, annaOnly).Return(true, nil)
	api.On("GetUsersByIds", []string{"id-anna"}).Return([]*model.User{anna}, nil)

	assert.Equal(t, "Updated `@backend`. Members: `@anna`", execute(api, "/groups remove backend @oleh"))
}

func TestExecute_RemoveLastMember(t *testing.T) {
	api := newAdminAPI(t)
	api.On("GetUsersByUsernames", []string{"anna"}).Return([]*model.User{anna}, nil)
	api.On("KVGet", key).Return(annaOnly, nil)
	api.On("KVCompareAndSet", key, annaOnly, []byte(`{"name":"backend","member_ids":[]}`)).Return(true, nil)

	assert.Equal(t, "Updated `@backend`. It has no members.", execute(api, "/groups remove backend @anna"))
}

func TestExecute_Delete(t *testing.T) {
	api := newAdminAPI(t)
	api.On("KVGet", key).Return(annaOnly, nil)
	api.On("KVCompareAndDelete", key, annaOnly).Return(true, nil)

	assert.Equal(t, "Deleted `@backend`.", execute(api, "/groups delete backend"))
}

func TestExecute_ChangesNeedSystemAdmin(t *testing.T) {
	for _, text := range []string{
		"/groups create backend @anna",
		"/groups add backend @anna",
		"/groups remove backend @anna",
		"/groups delete backend",
	} {
		t.Run(text, func(t *testing.T) {
			api := newAPI(t)
			api.On("HasPermissionTo", callerID, model.PermissionManageSystem).Return(false)

			assert.Equal(t, "Only system administrators can change groups.", execute(api, text))
		})
	}
}

func TestExecute_ReadingNeedsNoPermission(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVList", 0, 200).Return([]string{"group_frontend", key}, nil)

		assert.Equal(t, "Groups: `@backend` `@frontend`", execute(api, "/groups list"))
	})

	t.Run("empty list", func(t *testing.T) {
		api := newAPI(t)
		api.On("KVList", 0, 200).Return(nil, nil)

		assert.Equal(t, "There are no groups yet.", execute(api, "/groups list"))
	})

	t.Run("show", func(t *testing.T) {
		raw := []byte(`{"name":"backend","member_ids":["id-anna","id-ivan"]}`)
		api := newAPI(t)
		api.On("KVGet", key).Return(raw, nil)
		api.On("GetUsersByIds", []string{"id-anna", "id-ivan"}).Return([]*model.User{ivan, anna}, nil)

		got := execute(api, "/groups show backend")

		assert.Equal(t, "Group `@backend`. Members: `@anna` `@ivan` (deactivated)", got)
	})

	t.Run("show without a name", func(t *testing.T) {
		assert.Contains(t, execute(newAPI(t), "/groups show"), "Usage: `/groups show")
	})

	for _, text := range []string{"/groups", "/groups help", "/groups dance"} {
		t.Run(text, func(t *testing.T) {
			assert.Contains(t, execute(newAPI(t), text), "/groups create <name> @user...")
		})
	}
}

func TestExecute_ServerErrorIsLogged(t *testing.T) {
	api := newAPI(t)
	api.On("KVList", 0, 200).Return(nil, appError(http.StatusInternalServerError))
	api.On("LogError", mock.Anything, "command", "list", "error", mock.Anything).Return()

	assert.Contains(t, execute(api, "/groups list"), "Something went wrong")
}

func TestDefinition(t *testing.T) {
	definition := command.Definition()

	require.NoError(t, definition.AutocompleteData.IsValid())
	assert.Equal(t, "groups", definition.Trigger)
	assert.True(t, definition.AutoComplete)

	roles := map[string]string{}
	for _, sub := range definition.AutocompleteData.SubCommands {
		roles[sub.Trigger] = sub.RoleID
	}

	assert.Equal(t, map[string]string{
		"create": model.SystemAdminRoleId,
		"add":    model.SystemAdminRoleId,
		"remove": model.SystemAdminRoleId,
		"delete": model.SystemAdminRoleId,
		"list":   model.SystemUserRoleId,
		"show":   model.SystemUserRoleId,
		"help":   model.SystemUserRoleId,
	}, roles)
}
