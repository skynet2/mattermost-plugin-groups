// Package groups stores named groups of users, one key per group.
package groups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	MaxMembers = 25

	keyPrefix   = "group_"
	keysPerPage = 200
	maxAttempts = 5
)

var (
	ErrNotFound    = errors.New("group not found")
	ErrExists      = errors.New("group already exists")
	ErrTooMany     = errors.New("too many members")
	ErrConflict    = errors.New("group is being changed by someone else")
	ErrInvalidName = errors.New("invalid group name")
	ErrReserved    = errors.New("reserved group name")
)

// validName is stricter than a username at the ends: punctuation there is not part of a mention.
var validName = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,62}[a-z0-9])?$`)

type Group struct {
	Name      string   `json:"name"`
	MemberIDs []string `json:"member_ids"`
}

type Store struct {
	kv KV
}

func NewStore(kv KV) *Store {
	return &Store{kv: kv}
}

func ValidateName(name string) error {
	if !validName.MatchString(name) {
		return ErrInvalidName
	}

	if slices.Contains([]string{"all", "channel", "here"}, name) {
		return ErrReserved
	}

	return nil
}

// Names returns the names of all groups in alphabetical order.
func (s *Store) Names(ctx context.Context) ([]string, error) {
	var names []string

	for page := 0; ; page++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("list groups: %w", err)
		}

		keys, appErr := s.kv.KVList(page, keysPerPage)
		if appErr != nil {
			return nil, fmt.Errorf("list groups: %w", appErr)
		}

		for _, key := range keys {
			if name, ok := strings.CutPrefix(key, keyPrefix); ok {
				names = append(names, name)
			}
		}

		if len(keys) < keysPerPage {
			slices.Sort(names)
			return names, nil
		}
	}
}

func (s *Store) Get(ctx context.Context, name string) (Group, error) {
	raw, err := s.read(ctx, name)
	if err != nil {
		return Group{}, err
	}

	return decode(name, raw)
}

func (s *Store) Create(ctx context.Context, name string, memberIDs []string) (Group, error) {
	if err := ValidateName(name); err != nil {
		return Group{}, err
	}

	group := Group{Name: name, MemberIDs: union(nil, memberIDs)}

	created, err := s.replace(ctx, nil, group)
	if err != nil {
		return Group{}, err
	}

	if !created {
		return Group{}, ErrExists
	}

	return group, nil
}

func (s *Store) Add(ctx context.Context, name string, memberIDs []string) (Group, error) {
	return s.update(ctx, name, func(current []string) []string {
		return union(current, memberIDs)
	})
}

func (s *Store) Remove(ctx context.Context, name string, memberIDs []string) (Group, error) {
	return s.update(ctx, name, func(current []string) []string {
		return slices.DeleteFunc(slices.Clone(current), func(id string) bool {
			return slices.Contains(memberIDs, id)
		})
	})
}

func (s *Store) Delete(ctx context.Context, name string) error {
	for range maxAttempts {
		raw, err := s.read(ctx, name)
		if err != nil {
			return err
		}

		deleted, appErr := s.kv.KVCompareAndDelete(keyPrefix+name, raw)
		if appErr != nil {
			return fmt.Errorf("delete group %s: %w", name, appErr)
		}

		if deleted {
			return nil
		}
	}

	return ErrConflict
}

// update writes only if nobody changed the group since it was read, and starts over otherwise.
func (s *Store) update(ctx context.Context, name string, change func([]string) []string) (Group, error) {
	for range maxAttempts {
		raw, err := s.read(ctx, name)
		if err != nil {
			return Group{}, err
		}

		group, err := decode(name, raw)
		if err != nil {
			return Group{}, err
		}

		changed := change(group.MemberIDs)
		if slices.Equal(changed, group.MemberIDs) {
			return group, nil
		}

		group.MemberIDs = changed

		replaced, err := s.replace(ctx, raw, group)
		if err != nil {
			return Group{}, err
		}

		if replaced {
			return group, nil
		}
	}

	return Group{}, ErrConflict
}

func (s *Store) read(ctx context.Context, name string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("read group %s: %w", name, err)
	}

	raw, appErr := s.kv.KVGet(keyPrefix + name)
	if appErr != nil {
		return nil, fmt.Errorf("read group %s: %w", name, appErr)
	}

	if raw == nil {
		return nil, ErrNotFound
	}

	return raw, nil
}

// replace stores group if the stored value is still old. A nil old means that the group must not exist.
func (s *Store) replace(ctx context.Context, old []byte, group Group) (bool, error) {
	if len(group.MemberIDs) > MaxMembers {
		return false, ErrTooMany
	}

	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("save group %s: %w", group.Name, err)
	}

	raw, err := json.Marshal(group)
	if err != nil {
		return false, fmt.Errorf("encode group %s: %w", group.Name, err)
	}

	replaced, appErr := s.kv.KVCompareAndSet(keyPrefix+group.Name, old, raw)
	if appErr != nil {
		return false, fmt.Errorf("save group %s: %w", group.Name, appErr)
	}

	return replaced, nil
}

func decode(name string, raw []byte) (Group, error) {
	var group Group
	if err := json.Unmarshal(raw, &group); err != nil {
		return Group{}, fmt.Errorf("decode group %s: %w", name, err)
	}

	return group, nil
}

func union(current, added []string) []string {
	merged := slices.Clone(current)

	for _, id := range added {
		if !slices.Contains(merged, id) {
			merged = append(merged, id)
		}
	}

	return merged
}
