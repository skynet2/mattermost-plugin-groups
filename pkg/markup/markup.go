// Package markup finds the parts of a Markdown message in which the server looks for mentions.
package markup

import (
	"cmp"
	"slices"

	"github.com/mattermost/mattermost/server/public/shared/markdown"

	"github.com/skynet2/mattermost-plugin-groups/pkg/mention"
)

// TextSpans returns the visible text of message, in order. Code, URLs and link targets are left out.
// It uses the server's own parser, so both agree on what counts as a mention.
func TextSpans(message string) []mention.Span {
	var spans []mention.Span

	markdown.Inspect(message, func(node any) bool {
		if text, ok := node.(*markdown.Text); ok {
			// The parser reports the decoded length of an HTML entity, which can run past the end.
			end := min(text.Range.End, len(message))
			spans = append(spans, mention.Span{Start: text.Range.Position, End: end})
		}

		return true
	})

	return merge(spans)
}

// merge joins spans that touch: the parser splits text at characters such as "w" and ":".
func merge(spans []mention.Span) []mention.Span {
	slices.SortFunc(spans, func(a, b mention.Span) int {
		return cmp.Compare(a.Start, b.Start)
	})

	var merged []mention.Span

	for _, span := range spans {
		last := len(merged) - 1
		if last >= 0 && span.Start <= merged[last].End {
			merged[last].End = max(merged[last].End, span.End)
			continue
		}

		merged = append(merged, span)
	}

	return merged
}
