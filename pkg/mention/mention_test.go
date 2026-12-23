package mention_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/skynet2/mattermost-plugin-groups/pkg/mention"
)

func whole(text string) []mention.Span {
	return []mention.Span{{Start: 0, End: len(text)}}
}

func members() map[string][]string {
	return map[string][]string{
		"backend":  {"anna", "oleh"},
		"frontend": {"maria"},
		"empty":    {},
	}
}

func TestExpand_Expands(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"start of message", "@backend can you look?", "@backend (@anna @oleh) can you look?"},
		{"end of message", "ping @backend", "ping @backend (@anna @oleh)"},
		{"comma", "@backend, look", "@backend (@anna @oleh), look"},
		{"full stop", "ask @backend.", "ask @backend (@anna @oleh)."},
		{"colon", "@backend: look", "@backend (@anna @oleh): look"},
		{"ellipsis", "@backend...", "@backend (@anna @oleh)..."},
		{"trailing hyphen", "@backend- look", "@backend (@anna @oleh)- look"},
		{"italic underscores", "_@backend_", "_@backend (@anna @oleh)_"},
		{"bold", "**@backend**", "**@backend (@anna @oleh)**"},
		{"brackets", "(@backend)", "(@backend (@anna @oleh))"},
		{"prefix with colon", "cc:@backend", "cc:@backend (@anna @oleh)"},
		{"case-insensitive", "@BackEnd look", "@BackEnd (@anna @oleh) look"},
		{"next line", "hi\n@backend\nbye", "hi\n@backend (@anna @oleh)\nbye"},
		{"non-latin text around", "Привіт @backend, гляньте", "Привіт @backend (@anna @oleh), гляньте"},
		{"same group twice", "@backend and @backend", "@backend (@anna @oleh) and @backend"},
		{"same group twice in other case", "@backend @BACKEND", "@backend (@anna @oleh) @BACKEND"},
		{"several groups", "@backend @frontend", "@backend (@anna @oleh) @frontend (@maria)"},
		{"groups joined by slash", "@backend/@frontend", "@backend (@anna @oleh)/@frontend (@maria)"},
		{
			"hand-written brackets in a new post",
			"@backend (@oleh) look",
			"@backend (@anna @oleh) (@oleh) look",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mention.Expand(mention.Request{
				Text: tc.in, Spans: whole(tc.in), Members: members(), MaxRunes: 1000,
			})

			assert.Equal(t, tc.want, got)
		})
	}
}

func TestExpand_LeavesUnchanged(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"no mention", "backend is down"},
		{"unknown name", "@design look"},
		{"longer name with hyphen", "@backend-old"},
		{"longer name with dot", "@backend.x"},
		{"longer name with underscore", "@backend_x"},
		{"longer name with letters", "@backends"},
		{"longer name with non-latin letters", "@backendи"},
		{"longer name with colon", "@backend:remote"},
		{"email", "mail me@backend now"},
		{"email with trailing underscore", "me_@backend"},
		{"double at", "@@backend"},
		{"joined names", "@backend@frontend"},
		{"address without scheme", "see example.com/@backend"},
		{"group with nobody left", "@empty look"},
		{"bare at", "@ backend"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mention.Expand(mention.Request{
				Text: tc.in, Spans: whole(tc.in), Members: members(), MaxRunes: 1000,
			})

			assert.Equal(t, tc.in, got)
		})
	}
}

func TestExpand_Edited(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"already expanded", "@backend (@anna @oleh) look", "@backend (@anna @oleh) look"},
		{"already expanded with old members", "@backend (@petro) look", "@backend (@petro) look"},
		{
			"second mention of an expanded group",
			"@backend (@anna @oleh) and @backend",
			"@backend (@anna @oleh) and @backend",
		},
		{
			"mention added before the expanded one",
			"@backend again: @backend (@anna @oleh)",
			"@backend again: @backend (@anna @oleh)",
		},
		{
			"new group added next to an expanded one",
			"@backend (@anna @oleh) @frontend",
			"@backend (@anna @oleh) @frontend (@maria)",
		},
		{"ordinary brackets", "@backend (today)", "@backend (@anna @oleh) (today)"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mention.Expand(mention.Request{
				Text: tc.in, Spans: whole(tc.in), Members: members(), MaxRunes: 1000, Edited: true,
			})

			assert.Equal(t, tc.want, got)
		})
	}
}

func TestExpand_OnlyInsideSpans(t *testing.T) {
	text := "`@backend` @backend"

	got := mention.Expand(mention.Request{
		Text: text, Spans: []mention.Span{{Start: 10, End: len(text)}}, Members: members(), MaxRunes: 1000,
	})

	assert.Equal(t, "`@backend` @backend (@anna @oleh)", got)
}

// The brackets that Expand adds can turn the text around them into a link, which has no span.
func TestExpand_EditedFindsExpansionOutsideSpans(t *testing.T) {
	text := "[x]((@backend (@anna @oleh))@backend"

	got := mention.Expand(mention.Request{
		Text: text, Spans: []mention.Span{{Start: 28, End: len(text)}}, Members: members(), MaxRunes: 1000, Edited: true,
	})

	assert.Equal(t, text, got)
}

func TestExpand_SpanEndsInsideWord(t *testing.T) {
	text := "@backendwww.example.com"

	got := mention.Expand(mention.Request{
		Text: text, Spans: []mention.Span{{Start: 0, End: 8}}, Members: members(), MaxRunes: 1000,
	})

	assert.Equal(t, text, got)
}

func TestExpand_LengthLimit(t *testing.T) {
	// The expanded text is 33 characters. The padding takes 2 bytes per character.
	text := "@backend " + strings.Repeat("я", 10)
	expanded := "@backend (@anna @oleh) " + strings.Repeat("я", 10)

	t.Run("fits exactly", func(t *testing.T) {
		got := mention.Expand(
			mention.Request{Text: text, Spans: whole(text), Members: members(), MaxRunes: 33},
		)

		assert.Equal(t, expanded, got)
	})

	t.Run("one over", func(t *testing.T) {
		got := mention.Expand(
			mention.Request{Text: text, Spans: whole(text), Members: members(), MaxRunes: 32},
		)

		assert.Equal(t, text, got)
	})
}

func TestNames(t *testing.T) {
	text := "@Backend, @frontend. @backend me@example.com @x-y"

	assert.Equal(t, []string{"backend", "frontend", "x-y"}, mention.Names(text, whole(text)))
}
