package app_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/skynet2/mattermost-plugin-groups/pkg/app"
)

const expanded = "@backend (@anna @oleh) look"

var (
	anna  = &model.User{Id: "id-anna", Username: "anna"}
	oleh  = &model.User{Id: "id-oleh", Username: "oleh"}
	maria = &model.User{Id: "id-maria", Username: "maria"}
	ivan  = &model.User{Id: "id-ivan", Username: "ivan", DeleteAt: 1}
)

func newPlugin(t *testing.T) (*app.Plugin, *plugintest.API) {
	api := &plugintest.API{}
	api.On("RegisterCommand", mock.Anything).Return(nil)
	t.Cleanup(func() { api.AssertExpectations(t) })

	p := &app.Plugin{}
	p.SetAPI(api)
	require.NoError(t, p.OnActivate())

	return p, api
}

func withGroup(api *plugintest.API, memberIDs []string, users ...*model.User) {
	raw := `{"name":"backend","member_ids":["` + strings.Join(memberIDs, `","`) + `"]}`
	api.On("KVList", 0, 200).Return([]string{"group_backend", "group_other"}, nil)
	api.On("KVGet", "group_backend").Return([]byte(raw), nil)
	api.On("GetUsersByIds", memberIDs).Return(users, nil)
}

func post(message string) *model.Post {
	return &model.Post{Id: "post", UserId: "author", Message: message}
}

func appError() *model.AppError {
	return model.NewAppError("test", "test.error", nil, "", http.StatusInternalServerError)
}

func TestMessageWillBePosted_Expands(t *testing.T) {
	webhook := post("@backend look")
	webhook.UserId = "id-anna"
	webhook.AddProp(model.PostPropsFromWebhook, "true")

	bot := post("@backend look")
	bot.AddProp(model.PostPropsFromBot, "true")

	cases := []struct {
		name string
		in   *model.Post
	}{
		{"person", post("@backend look")},
		{"bot", bot},
		{"webhook owned by a member", webhook},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, api := newPlugin(t)
			withGroup(api, []string{"id-anna", "id-oleh"}, oleh, anna)

			got, reason := p.MessageWillBePosted(&plugin.Context{}, tc.in)

			assert.Empty(t, reason)
			require.NotNil(t, got)
			assert.Equal(t, expanded, got.Message)
		})
	}
}

func TestMessageWillBePosted_LeavesOut(t *testing.T) {
	cases := []struct {
		name      string
		memberIDs []string
		users     []*model.User
	}{
		{
			"author",
			[]string{"author", "id-anna", "id-oleh"},
			[]*model.User{{Id: "author", Username: "me"}, anna, oleh},
		},
		{"deactivated user", []string{"id-anna", "id-ivan", "id-oleh"}, []*model.User{anna, ivan, oleh}},
		{"erased user", []string{"id-anna", "id-gone", "id-oleh"}, []*model.User{anna, oleh}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, api := newPlugin(t)
			withGroup(api, tc.memberIDs, tc.users...)

			got, _ := p.MessageWillBePosted(&plugin.Context{}, post("@backend look"))

			require.NotNil(t, got)
			assert.Equal(t, expanded, got.Message)
		})
	}
}

func TestMessageWillBePosted_SeveralGroups(t *testing.T) {
	p, api := newPlugin(t)
	api.On("KVList", 0, 200).Return([]string{"group_backend", "group_frontend"}, nil)
	api.On("KVGet", "group_backend").Return([]byte(`{"name":"backend","member_ids":["id-anna"]}`), nil)
	api.On("KVGet", "group_frontend").Return([]byte(`{"name":"frontend","member_ids":["id-maria"]}`), nil)
	api.On("GetUsersByIds", []string{"id-anna", "id-maria"}).Return([]*model.User{anna, maria}, nil)

	got, _ := p.MessageWillBePosted(&plugin.Context{}, post("@backend @frontend"))

	require.NotNil(t, got)
	assert.Equal(t, "@backend (@anna) @frontend (@maria)", got.Message)
}

func TestMessageWillBePosted_LeavesPostAlone(t *testing.T) {
	system := post("@backend look")
	system.Type = model.PostTypeJoinChannel

	cases := []struct {
		name  string
		in    *model.Post
		setup func(api *plugintest.API)
	}{
		{"no mention", post("hello"), func(*plugintest.API) {}},
		{"only in code", post("`@backend`"), func(*plugintest.API) {}},
		{"system message", system, func(*plugintest.API) {}},
		{"not a group", post("@anna look"), func(api *plugintest.API) {
			api.On("KVList", 0, 200).Return([]string{"group_backend"}, nil)
		}},
		{"nobody left", post("@backend look"), func(api *plugintest.API) {
			withGroup(api, []string{"id-ivan"}, ivan)
		}},
		{"too long", post("@backend " + strings.Repeat("a", 16370)), func(api *plugintest.API) {
			withGroup(api, []string{"id-anna"}, anna)
		}},
		{"group deleted meanwhile", post("@backend look"), func(api *plugintest.API) {
			api.On("KVList", 0, 200).Return([]string{"group_backend"}, nil)
			api.On("KVGet", "group_backend").Return(nil, nil)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, api := newPlugin(t)
			tc.setup(api)

			got, reason := p.MessageWillBePosted(&plugin.Context{}, tc.in)

			assert.Nil(t, got)
			assert.Empty(t, reason)
		})
	}
}

// failures are the ways the server can let the plugin down. Each must be logged.
func failures() map[string]func(api *plugintest.API) {
	return map[string]func(api *plugintest.API){
		"list fails": func(api *plugintest.API) {
			api.On("KVList", 0, 200).Return(nil, appError())
		},
		"group fails": func(api *plugintest.API) {
			api.On("KVList", 0, 200).Return([]string{"group_backend"}, nil)
			api.On("KVGet", "group_backend").Return(nil, appError())
		},
		"users fail": func(api *plugintest.API) {
			api.On("KVList", 0, 200).Return([]string{"group_backend"}, nil)
			api.On("KVGet", "group_backend").
				Return([]byte(`{"name":"backend","member_ids":["id-anna"]}`), nil)
			api.On("GetUsersByIds", []string{"id-anna"}).Return(nil, appError())
		},
		"panic": func(api *plugintest.API) {
			api.On("KVList", 0, 200).Panic("boom")
		},
	}
}

func TestMessageWillBePosted_FailsOpen(t *testing.T) {
	for name, fail := range failures() {
		t.Run(name, func(t *testing.T) {
			p, api := newPlugin(t)
			fail(api)
			api.On("LogError", mock.Anything, "post_id", "post", "error", mock.Anything).Return().Once()

			got, reason := p.MessageWillBePosted(&plugin.Context{}, post("@backend look"))

			assert.Nil(t, got)
			assert.Empty(t, reason)
		})
	}
}

func TestMessageWillBeUpdated_Expands(t *testing.T) {
	p, api := newPlugin(t)
	withGroup(api, []string{"id-anna", "id-oleh"}, anna, oleh)

	got, reason := p.MessageWillBeUpdated(&plugin.Context{}, post("@backend look"), post("look"))

	assert.Empty(t, reason)
	require.NotNil(t, got)
	assert.Equal(t, expanded, got.Message)
}

func TestMessageWillBeUpdated_KeepsOldExpansion(t *testing.T) {
	p, api := newPlugin(t)
	withGroup(api, []string{"id-maria"}, maria)

	got, _ := p.MessageWillBeUpdated(&plugin.Context{}, post(expanded+" again"), post(expanded))

	require.NotNil(t, got)
	assert.Equal(t, expanded+" again", got.Message)
}

func TestMessageWillBeUpdated_IgnoresChangesOutsideTheText(t *testing.T) {
	p, _ := newPlugin(t)
	pinned := post("@backend look")
	pinned.IsPinned = true

	got, _ := p.MessageWillBeUpdated(&plugin.Context{}, pinned, post("@backend look"))

	assert.Equal(t, pinned, got)
}

func TestMessageWillBeUpdated_FailsOpen(t *testing.T) {
	for name, fail := range failures() {
		t.Run(name, func(t *testing.T) {
			p, api := newPlugin(t)
			fail(api)
			api.On("LogError", mock.Anything, "post_id", "post", "error", mock.Anything).Return().Once()

			got, reason := p.MessageWillBeUpdated(&plugin.Context{}, post("@backend look"), post("look"))

			assert.Empty(t, reason)
			assert.Equal(t, post("@backend look"), got)
		})
	}
}

func TestExecuteCommand_AnswersOnlyTheCaller(t *testing.T) {
	p, _ := newPlugin(t)

	got, appErr := p.ExecuteCommand(
		&plugin.Context{},
		&model.CommandArgs{UserId: "author", Command: "/groups help"},
	)

	require.Nil(t, appErr)
	assert.Equal(t, model.CommandResponseTypeEphemeral, got.ResponseType)
	assert.Contains(t, got.Text, "/groups create")
}

func TestOnActivate_ReportsCommandError(t *testing.T) {
	api := &plugintest.API{}
	api.On("RegisterCommand", mock.Anything).Return(assert.AnError)

	p := &app.Plugin{}
	p.SetAPI(api)

	assert.ErrorIs(t, p.OnActivate(), assert.AnError)
}
