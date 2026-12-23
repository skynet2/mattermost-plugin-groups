package groups

import "github.com/mattermost/mattermost/server/public/model"

// KV is the part of the plugin API that the store needs.
type KV interface {
	KVGet(key string) ([]byte, *model.AppError)
	KVList(page, perPage int) ([]string, *model.AppError)
	KVCompareAndSet(key string, oldValue, newValue []byte) (bool, *model.AppError)
	KVCompareAndDelete(key string, oldValue []byte) (bool, *model.AppError)
}
