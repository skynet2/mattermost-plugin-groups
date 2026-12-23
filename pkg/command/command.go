// Package command implements the /groups slash command.
package command

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/mattermost/mattermost/server/public/model"

	"github.com/skynet2/mattermost-plugin-groups/pkg/groups"
)

const (
	trigger = "groups"

	helpText = "Mention a group, for example `@backend`, and its members are notified.\n" +
		"* `/groups list`: all groups\n" +
		"* `/groups show <name>`: members of a group\n" +
		"* `/groups help`: this text\n\n" +
		"For system administrators:\n" +
		"* `/groups create <name> @user...`\n" +
		"* `/groups add <name> @user...`\n" +
		"* `/groups remove <name> @user...`\n" +
		"* `/groups delete <name>`"
)

// replyError is a refusal whose text is shown to the caller.
type replyError string

func (e replyError) Error() string {
	return string(e)
}

type Handler struct {
	store Store
	users Users
	log   Logger
}

func NewHandler(store Store, users Users, log Logger) *Handler {
	return &Handler{store: store, users: users, log: log}
}

// Definition describes the command and its autocomplete to the server.
func Definition() *model.Command {
	root := model.NewAutocompleteData(trigger, "[command]", "Manage groups that can be mentioned")

	for _, sub := range []struct {
		name, help, role string
		takesName        bool
		takesUsers       bool
	}{
		{"create", "Create a group", model.SystemAdminRoleId, true, true},
		{"add", "Add people to a group", model.SystemAdminRoleId, true, true},
		{"remove", "Remove people from a group", model.SystemAdminRoleId, true, true},
		{"delete", "Delete a group", model.SystemAdminRoleId, true, false},
		{"list", "List all groups", model.SystemUserRoleId, false, false},
		{"show", "Show the members of a group", model.SystemUserRoleId, true, false},
		{"help", "Show help", model.SystemUserRoleId, false, false},
	} {
		data := model.NewAutocompleteData(sub.name, "", sub.help)
		data.RoleID = sub.role

		if sub.takesName {
			data.AddTextArgument("Group name", "<name>", "")
		}

		if sub.takesUsers {
			data.AddTextArgument("People", "@user...", "")
		}

		root.AddCommand(data)
	}

	return &model.Command{
		Trigger:          trigger,
		DisplayName:      "Groups",
		Description:      "Manage groups that can be mentioned",
		AutoComplete:     true,
		AutoCompleteDesc: "Manage groups that can be mentioned",
		AutoCompleteHint: "[command]",
		AutocompleteData: root,
	}
}

// Execute runs the command typed by the user and returns the reply.
func (h *Handler) Execute(ctx context.Context, userID, text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || unicode.IsSpace(r)
	})
	if len(words) < 2 {
		return helpText
	}

	action, args := strings.ToLower(words[1]), words[2:]
	for i := range args {
		args[i] = strings.ToLower(strings.TrimPrefix(args[i], "@"))
	}

	reply, err := h.run(ctx, userID, action, args)

	var refusal replyError
	if errors.As(err, &refusal) {
		return refusal.Error()
	}

	if err != nil {
		h.log.LogError("Failed to run /groups", "command", action, "error", err.Error())
		return "Something went wrong. The details are in the server log."
	}

	return reply
}

func (h *Handler) run(ctx context.Context, userID, action string, args []string) (string, error) {
	switch action {
	case "create", "add", "remove", "delete":
		if !h.users.HasPermissionTo(userID, model.PermissionManageSystem) {
			return "", replyError("Only system administrators can change groups.")
		}
	}

	switch action {
	case "create":
		return h.create(ctx, args)
	case "add":
		return h.changeMembers(ctx, action, args, h.store.Add)
	case "remove":
		return h.changeMembers(ctx, action, args, h.store.Remove)
	case "delete":
		return h.delete(ctx, args)
	case "list":
		return h.list(ctx)
	case "show":
		return h.show(ctx, args)
	default:
		return helpText, nil
	}
}

func (h *Handler) create(ctx context.Context, args []string) (string, error) {
	if len(args) < 2 {
		return "", replyError("Usage: `/groups create <name> @user...`")
	}

	name := args[0]
	if err := groups.ValidateName(name); err != nil {
		return "", explain(name, err)
	}

	_, appErr := h.users.GetUserByUsername(name)
	if appErr == nil {
		return "", replyError(
			fmt.Sprintf("There is already a user called %s. Choose another name.", quote(name)),
		)
	}

	if appErr.StatusCode != http.StatusNotFound {
		return "", fmt.Errorf("look up user %s: %w", name, appErr)
	}

	memberIDs, err := h.resolve(args[1:])
	if err != nil {
		return "", err
	}

	group, err := h.store.Create(ctx, name, memberIDs)
	if err != nil {
		return "", explain(name, err)
	}

	return h.describe("Created", group)
}

func (h *Handler) changeMembers(
	ctx context.Context,
	action string,
	args []string,
	change func(ctx context.Context, name string, memberIDs []string) (groups.Group, error),
) (string, error) {
	if len(args) < 2 {
		return "", replyError(fmt.Sprintf("Usage: `/groups %s <name> @user...`", action))
	}

	memberIDs, err := h.resolve(args[1:])
	if err != nil {
		return "", err
	}

	group, err := change(ctx, args[0], memberIDs)
	if err != nil {
		return "", explain(args[0], err)
	}

	return h.describe("Updated", group)
}

func (h *Handler) delete(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", replyError("Usage: `/groups delete <name>`")
	}

	if err := h.store.Delete(ctx, args[0]); err != nil {
		return "", explain(args[0], err)
	}

	return fmt.Sprintf("Deleted %s.", quote(args[0])), nil
}

func (h *Handler) list(ctx context.Context) (string, error) {
	names, err := h.store.Names(ctx)
	if err != nil {
		return "", err
	}

	if len(names) == 0 {
		return "There are no groups yet.", nil
	}

	return "Groups: " + quoteAll(names), nil
}

func (h *Handler) show(ctx context.Context, args []string) (string, error) {
	if len(args) != 1 {
		return "", replyError("Usage: `/groups show <name>`")
	}

	group, err := h.store.Get(ctx, args[0])
	if err != nil {
		return "", explain(args[0], err)
	}

	return h.describe("Group", group)
}

// resolve turns usernames into user IDs. It refuses the whole list if one name is unknown.
func (h *Handler) resolve(usernames []string) ([]string, error) {
	users, appErr := h.users.GetUsersByUsernames(usernames)
	if appErr != nil {
		return nil, fmt.Errorf("look up users: %w", appErr)
	}

	idByName := make(map[string]string, len(users))
	for _, user := range users {
		idByName[user.Username] = user.Id
	}

	var memberIDs, unknown []string

	for _, username := range usernames {
		id, ok := idByName[username]
		if !ok {
			unknown = append(unknown, username)
			continue
		}

		memberIDs = append(memberIDs, id)
	}

	if len(unknown) > 0 {
		return nil, replyError(fmt.Sprintf("No such user: %s. Nothing was changed.", quoteAll(unknown)))
	}

	return memberIDs, nil
}

func (h *Handler) describe(prefix string, group groups.Group) (string, error) {
	if len(group.MemberIDs) == 0 {
		return fmt.Sprintf("%s %s. It has no members.", prefix, quote(group.Name)), nil
	}

	users, appErr := h.users.GetUsersByIds(group.MemberIDs)
	if appErr != nil {
		return "", fmt.Errorf("look up members of %s: %w", group.Name, appErr)
	}

	slices.SortFunc(users, func(a, b *model.User) int {
		return strings.Compare(a.Username, b.Username)
	})

	members := make([]string, 0, len(users))

	for _, user := range users {
		member := quote(user.Username)
		if user.DeleteAt != 0 {
			member += " (deactivated)"
		}

		members = append(members, member)
	}

	return fmt.Sprintf("%s %s. Members: %s", prefix, quote(group.Name), strings.Join(members, " ")), nil
}

// explain turns the store's refusals into text for the caller. Other errors stay as they are.
func explain(name string, err error) error {
	switch {
	case errors.Is(err, groups.ErrInvalidName):
		return replyError(fmt.Sprintf(
			"`%s` cannot be used as a mention. Use up to 64 letters a-z, digits, dots, hyphens and underscores. "+
				"Start and end with a letter or a digit.",
			name,
		))
	case errors.Is(err, groups.ErrReserved):
		return replyError(
			fmt.Sprintf("%s already has a meaning in Mattermost. Choose another name.", quote(name)),
		)
	case errors.Is(err, groups.ErrExists):
		return replyError(
			fmt.Sprintf("%s already exists. Use `/groups add` to add people to it.", quote(name)),
		)
	case errors.Is(err, groups.ErrNotFound):
		return replyError(
			fmt.Sprintf("There is no group %s. `/groups list` shows all groups.", quote(name)),
		)
	case errors.Is(err, groups.ErrTooMany):
		return replyError(
			fmt.Sprintf("A group can have at most %d members. Nothing was changed.", groups.MaxMembers),
		)
	case errors.Is(err, groups.ErrConflict):
		return replyError("Someone else is changing this group. Nothing was changed, please try again.")
	default:
		return err
	}
}

func quote(name string) string {
	return "`@" + name + "`"
}

func quoteAll(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = quote(name)
	}

	return strings.Join(quoted, " ")
}
