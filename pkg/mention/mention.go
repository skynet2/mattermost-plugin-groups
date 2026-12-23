// Package mention finds group mentions in message text and writes the members' names after them.
package mention

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// trailingPunctuation may follow a mention without being part of the name, as on the server.
const trailingPunctuation = ".-:_"

// expansion matches what Expand writes after a group name.
var expansion = regexp.MustCompile(`^ \(@[^\s()]+(?: @[^\s()]+)*\)`)

// Span is a byte range of a message in which mentions count.
type Span struct {
	Start int
	End   int
}

type Request struct {
	Text  string
	Spans []Span
	// Members maps a lowercase group name to the usernames to write after it.
	Members  map[string][]string
	MaxRunes int
	// Edited says that Text may already contain expansions. They are kept as they are.
	Edited bool
}

type token struct {
	name string
	end  int
}

// Names returns the distinct lowercase names mentioned in text, in order of appearance.
func Names(text string, spans []Span) []string {
	var names []string
	seen := make(map[string]bool)

	for _, t := range tokens(text, spans) {
		if !seen[t.name] {
			seen[t.name] = true
			names = append(names, t.name)
		}
	}

	return names
}

// Expand writes the members after the first mention of each group. It returns the text unchanged
// when the result would be longer than MaxRunes.
func Expand(req Request) string {
	found := tokens(req.Text, req.Spans)
	done := make(map[string]bool)

	if req.Edited {
		// Look at the whole text: an expansion can change what the text around it means in Markdown.
		for _, t := range tokens(req.Text, []Span{{Start: 0, End: len(req.Text)}}) {
			if expansion.MatchString(req.Text[t.end:]) {
				done[t.name] = true
			}
		}
	}

	var out strings.Builder
	copied := 0

	for _, t := range found {
		usernames := req.Members[t.name]
		if done[t.name] || len(usernames) == 0 {
			continue
		}

		done[t.name] = true
		out.WriteString(req.Text[copied:t.end])
		out.WriteString(" (@" + strings.Join(usernames, " @") + ")")
		copied = t.end
	}

	out.WriteString(req.Text[copied:])

	if utf8.RuneCountInString(out.String()) > req.MaxRunes {
		return req.Text
	}

	return out.String()
}

func tokens(text string, spans []Span) []token {
	var found []token

	for _, span := range spans {
		for i := span.Start; i < span.End; i++ {
			if text[i] != '@' || !startsMention(text[:i]) {
				continue
			}

			word := leadingWord(text[i+1 : span.End])
			wordEnd := i + 1 + len(word)
			name := strings.TrimRight(word, trailingPunctuation)
			cut := wordEnd == span.End && startsWithLetterOrNumber(text[wordEnd:])

			if name != "" && !cut {
				found = append(found, token{name: strings.ToLower(name), end: i + 1 + len(name)})
			}

			i = wordEnd - 1
		}
	}

	return found
}

// startsMention reports whether an @ that follows before can start a mention.
func startsMention(before string) bool {
	last, _ := utf8.DecodeLastRuneInString(strings.TrimRight(before, "_"))
	if last == '@' || isLetterOrNumber(last) {
		return false
	}

	return last != '/' || !endsWithAddress(before)
}

// endsWithAddress reports whether before ends with an address typed without a scheme: example.com/
func endsWithAddress(before string) bool {
	word := before[strings.LastIndexFunc(before, unicode.IsSpace)+1:]

	return strings.Contains(word, ".") && !strings.Contains(word, "@")
}

func leadingWord(text string) string {
	end := strings.IndexFunc(text, func(r rune) bool {
		return r != '@' && !strings.ContainsRune(trailingPunctuation, r) && !isLetterOrNumber(r)
	})
	if end == -1 {
		return text
	}

	return text[:end]
}

func startsWithLetterOrNumber(text string) bool {
	first, _ := utf8.DecodeRuneInString(text)

	return isLetterOrNumber(first)
}

func isLetterOrNumber(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}
