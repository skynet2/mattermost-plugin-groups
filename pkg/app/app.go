// Package app connects group mentions to the Mattermost server.
package app

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"

	"github.com/skynet2/mattermost-plugin-groups/pkg/command"
	"github.com/skynet2/mattermost-plugin-groups/pkg/groups"
	"github.com/skynet2/mattermost-plugin-groups/pkg/markup"
	"github.com/skynet2/mattermost-plugin-groups/pkg/mention"
)

const (
	// The sender waits while a message is expanded, so give up early.
	expandTimeout  = 5 * time.Second
	commandTimeout = 15 * time.Second
)

type Plugin struct {
	plugin.MattermostPlugin

	store   *groups.Store
	command *command.Handler
}

func (p *Plugin) OnActivate() error {
	p.store = groups.NewStore(p.API)
	p.command = command.NewHandler(p.store, p.API, p.API)

	if err := p.API.RegisterCommand(command.Definition()); err != nil {
		return fmt.Errorf("register /groups: %w", err)
	}

	return nil
}

func (p *Plugin) ExecuteCommand(
	_ *plugin.Context,
	args *model.CommandArgs,
) (*model.CommandResponse, *model.AppError) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	return &model.CommandResponse{
		ResponseType: model.CommandResponseTypeEphemeral,
		Text:         p.command.Execute(ctx, args.UserId, args.Command),
	}, nil
}

// MessageWillBePosted returns nil to let the post through unchanged.
func (p *Plugin) MessageWillBePosted(_ *plugin.Context, post *model.Post) (*model.Post, string) {
	message := p.expandOrKeep(post, false)
	if message == post.Message {
		return nil, ""
	}

	post.Message = message

	return post, ""
}

// MessageWillBeUpdated always returns the post: here nil would reject the edit.
func (p *Plugin) MessageWillBeUpdated(_ *plugin.Context, newPost, oldPost *model.Post) (*model.Post, string) {
	// Pinning a post is an update too. It must not rewrite the text.
	if newPost.Message != oldPost.Message {
		newPost.Message = p.expandOrKeep(newPost, true)
	}

	return newPost, ""
}

// expandOrKeep returns the message as it was if anything goes wrong.
func (p *Plugin) expandOrKeep(post *model.Post, edited bool) string {
	message := post.Message

	func() {
		defer p.logPanic(post.Id)

		ctx, cancel := context.WithTimeout(context.Background(), expandTimeout)
		defer cancel()

		expanded, err := p.expand(ctx, post, edited)
		if err != nil {
			p.logFailure(post.Id, err.Error())
			return
		}

		message = expanded
	}()

	return message
}

func (p *Plugin) expand(ctx context.Context, post *model.Post, edited bool) (string, error) {
	if post.IsSystemMessage() {
		return post.Message, nil
	}

	spans := markup.TextSpans(post.Message)

	mentioned := mention.Names(post.Message, spans)
	if len(mentioned) == 0 {
		return post.Message, nil
	}

	members, err := p.members(ctx, post, mentioned)
	if err != nil {
		return "", err
	}

	return mention.Expand(mention.Request{
		Text:    post.Message,
		Spans:   spans,
		Members: members,
		// ponytail: the plugin API does not expose the server's limit. This is its value on every
		// database whose Posts.Message column has the standard size.
		MaxRunes: model.PostMessageMaxRunesV2,
		Edited:   edited,
	}), nil
}

// members returns the usernames to mention for each of the mentioned names that is a group.
func (p *Plugin) members(
	ctx context.Context,
	post *model.Post,
	mentioned []string,
) (map[string][]string, error) {
	existing, err := p.store.Names(ctx)
	if err != nil {
		return nil, err
	}

	var (
		found   []groups.Group
		userIDs []string
	)

	for _, name := range mentioned {
		if !slices.Contains(existing, name) {
			continue
		}

		group, err := p.store.Get(ctx, name)
		if errors.Is(err, groups.ErrNotFound) {
			continue
		}

		if err != nil {
			return nil, err
		}

		found = append(found, group)
		userIDs = append(userIDs, group.MemberIDs...)
	}

	if len(userIDs) == 0 {
		return map[string][]string{}, nil
	}

	users, appErr := p.API.GetUsersByIds(userIDs)
	if appErr != nil {
		return nil, fmt.Errorf("look up members: %w", appErr)
	}

	usernames := make(map[string]string, len(users))

	for _, user := range users {
		if user.DeleteAt == 0 && !isAuthor(user.Id, post) {
			usernames[user.Id] = user.Username
		}
	}

	members := make(map[string][]string, len(found))

	for _, group := range found {
		for _, id := range group.MemberIDs {
			if username, ok := usernames[id]; ok {
				members[group.Name] = append(members[group.Name], username)
			}
		}
	}

	return members, nil
}

// isAuthor does not count the owner of a webhook as the author, and neither does the server when it
// notifies people. Otherwise the owner would never see alerts sent to their own group.
func isAuthor(userID string, post *model.Post) bool {
	return userID == post.UserId && post.GetProp(model.PostPropsFromWebhook) != "true"
}

func (p *Plugin) logPanic(postID string) {
	if reason := recover(); reason != nil {
		p.logFailure(postID, fmt.Sprintf("panic: %v\n%s", reason, debug.Stack()))
	}
}

func (p *Plugin) logFailure(postID, reason string) {
	p.API.LogError(
		"Failed to expand group mentions, message left unchanged",
		"post_id",
		postID,
		"error",
		reason,
	)
}
