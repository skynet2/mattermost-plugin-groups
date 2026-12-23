# Group Mentions for Mattermost

Mattermost Team Edition has no custom user groups. This plugin adds them.

A system administrator creates a group:

```
/groups create backend @anna @oleh
```

Then anyone can write `@backend can you look?`. The message is saved as `@backend (@anna @oleh) can you look?`, so Anna and Oleh are notified the usual way, on phones too.

## Install

You need Mattermost 11.7 or later on Linux, x86-64 or arm64. No license is needed.

1. Download the `.tar.gz` for your server from the [latest release](https://github.com/skynet2/mattermost-plugin-groups/releases/latest): `linux-amd64` for x86-64, `linux-arm64` for arm64.
2. Open **System Console > Plugins > Plugin Management** and upload the file. If uploads are turned off, set `PluginSettings.EnableUploads` to `true` in `config.json` first.
3. Enable **Group Mentions**.

## Commands

| Command | Who | What it does |
|---|---|---|
| `/groups list` | everyone | shows all groups |
| `/groups show <name>` | everyone | shows the members of a group |
| `/groups help` | everyone | shows help |
| `/groups create <name> @user...` | system administrators | creates a group |
| `/groups add <name> @user...` | system administrators | adds people |
| `/groups remove <name> @user...` | system administrators | removes people |
| `/groups delete <name>` | system administrators | deletes a group |

Only you see the replies.

## How mentions work

- A group is not expanded inside code, links or email addresses.
- If a message mentions the same group twice, only the first mention is expanded.
- The author and deactivated users are left out. The owner of a webhook is not its author, so they are still mentioned.
- If something goes wrong, the message is posted as you wrote it and the error goes to the server log.

## Limits

- Group names do not appear in the `@` autocomplete.
- People who are not in the channel are not notified.
- Editing a message to add a group writes the names, but Mattermost does not notify anyone about edits.
- Only the message text is expanded, not the attachments that some webhooks send.
- A group has at most 25 members.
- A message that would become longer than 16383 characters is not expanded.

## Development

```
make test
make lint
make dist
```

`make dist` needs Go and `jq`. It writes one archive per architecture to `dist/`.

## License

[MIT](LICENSE)
