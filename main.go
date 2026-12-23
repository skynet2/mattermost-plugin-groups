package main

import (
	"github.com/mattermost/mattermost/server/public/plugin"

	"github.com/skynet2/mattermost-plugin-groups/pkg/app"
)

func main() {
	plugin.ClientMain(&app.Plugin{})
}
