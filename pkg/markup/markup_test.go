package markup_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/skynet2/mattermost-plugin-groups/pkg/markup"
	"github.com/skynet2/mattermost-plugin-groups/pkg/mention"
)

func expand(text string) string {
	return mention.Expand(mention.Request{
		Text:     text,
		Spans:    markup.TextSpans(text),
		Members:  map[string][]string{"backend": {"anna"}},
		MaxRunes: 1000,
	})
}

func TestTextSpans_ExpandsVisibleText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "@backend look", "@backend (@anna) look"},
		{"second line", "hi\n@backend look", "hi\n@backend (@anna) look"},
		{"after inline code", "`x` @backend", "`x` @backend (@anna)"},
		{"after code block", "```\n@backend\n```\n@backend", "```\n@backend\n```\n@backend (@anna)"},
		{"unclosed backtick", "a ` b @backend", "a ` b @backend (@anna)"},
		{"quote", "> @backend look", "> @backend (@anna) look"},
		{"list", "* one\n* @backend", "* one\n* @backend (@anna)"},
		{"heading", "# @backend", "# @backend (@anna)"},
		{"table", "| a |\n|---|\n| @backend |", "| a |\n|---|\n| @backend (@anna) |"},
		{"link text", "[ask @backend](https://example.com)", "[ask @backend (@anna)](https://example.com)"},
		{"after a link", "https://example.com @backend", "https://example.com @backend (@anna)"},
		{"before an emoji", "@backend :tada:", "@backend (@anna) :tada:"},
		{"after an entity", "a &amp; b @backend", "a &amp; b @backend (@anna)"},
		{"after a long entity", "&copy;&copy;@backend", "&copy;&copy;@backend (@anna)"},
		{"after an escape", `\* @backend`, `\* @backend (@anna)`},
		{"windows line ends", "hi\r\n@backend\r\nbye", "hi\r\n@backend (@anna)\r\nbye"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, expand(tc.in))
		})
	}
}

func TestTextSpans_SkipsCodeAndLinks(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"inline code", "run `@backend` now"},
		{"double backticks", "run ``a ` @backend`` now"},
		{"code block", "```\n@backend\n```"},
		{"code block with language", "```yaml\nowner: @backend\n```"},
		{"tilde code block", "~~~\n@backend\n~~~"},
		{"unclosed code block", "```\n@backend"},
		{"indented code block", "text\n\n    @backend"},
		{"code block in a quote", "> ```\n> @backend\n> ```"},
		{"link", "https://example.com/@backend"},
		{"link ending in the name", "https://example.com/?q=@backend"},
		{"link without scheme", "www.example.com/@backend"},
		{"link target", "[docs](https://example.com/@backend)"},
		{"link title", `[docs](https://example.com "@backend")`},
		{"reference link target", "[docs]\n\n[docs]: https://example.com/@backend"},
		{"email", "me@backend.com"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.in, expand(tc.in))
		})
	}
}
