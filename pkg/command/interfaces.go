package command

import (
	"context"

	"github.com/mattermost/mattermost/server/public/model"

	"github.com/skynet2/mattermost-plugin-groups/pkg/groups"
)

type Store interface {
	Names(ctx context.Context) ([]string, error)
	Get(ctx context.Context, name string) (groups.Group, error)
	Create(ctx context.Context, name string, memberIDs []string) (groups.Group, error)
	Add(ctx context.Context, name string, memberIDs []string) (groups.Group, error)
	Remove(ctx context.Context, name string, memberIDs []string) (groups.Group, error)
	Delete(ctx context.Context, name string) error
}

// Users is the part of the plugin API that looks up people and their rights.
type Users interface {
	GetUserByUsername(name string) (*model.User, *model.AppError)
	GetUsersByUsernames(usernames []string) ([]*model.User, *model.AppError)
	GetUsersByIds(userIDs []string) ([]*model.User, *model.AppError)
	HasPermissionTo(userID string, permission *model.Permission) bool
}

type Logger interface {
	LogError(msg string, keyValuePairs ...any)
}
