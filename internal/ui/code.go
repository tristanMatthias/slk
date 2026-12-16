package ui

import (
	"slices"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Code is coloured the same everywhere, in the diff and in markdown: with
// the terminal's own ANSI colours, foreground only, so whatever it's on
// supplies the background.

var tokenStyle sync.Map // chroma.TokenType → lipgloss.Style

// syntax is the colour of each kind of token. The most specific match wins:
// a token's type, then its category.
var syntax = map[chroma.TokenType]lipgloss.Style{
	chroma.Keyword:             FgS(Magenta),
	chroma.KeywordType:         FgS(Cyan),
	chroma.KeywordConstant:     FgS(Yellow),
	chroma.Name:                Plain,
	chroma.NameBuiltin:         FgS(Cyan),
	chroma.NameClass:           FgS(Cyan),
	chroma.NameConstant:        FgS(Yellow),
	chroma.NameException:       FgS(Red),
	chroma.NameFunction:        FgS(Blue),
	chroma.NameTag:             FgS(Red),
	chroma.NameAttribute:       FgS(Yellow),
	chroma.NameDecorator:       FgS(Yellow),
	chroma.Literal:             FgS(Yellow),
	chroma.LiteralString:       FgS(Green),
	chroma.LiteralStringEscape: FgS(Cyan),
	chroma.LiteralNumber:       FgS(Yellow),
	chroma.Comment:             Dim.Italic(true),
	chroma.CommentPreproc:      FgS(Magenta),
	chroma.Operator:            FgS(Cyan),
	chroma.GenericInserted:     FgS(Green),
	chroma.GenericDeleted:      FgS(Red),
	chroma.GenericPrompt:       Dim,
	chroma.Error:               Plain, // a lexer's doubt, not the author's mistake
}

func tokenStyleFor(t chroma.TokenType) lipgloss.Style {
	if st, ok := tokenStyle.Load(t); ok {
		return st.(lipgloss.Style)
	}
	st := Plain
	for _, k := range []chroma.TokenType{t, t.SubCategory(), t.Category()} {
		if s, ok := syntax[k]; ok {
			st = s
			break
		}
	}
	tokenStyle.Store(t, st)
	return st
}

// A Language colours code.
type Language struct{ lexer chroma.Lexer }

// LanguageOf is a file's language, by its name.
func LanguageOf(path string) Language { return language(lexers.Match(path)) }

// LanguageNamed is a language by the name on a markdown code block: "go",
// "ts", "shell".
func LanguageNamed(name string) Language {
	if name == "" {
		return language(nil)
	}
	l := lexers.Get(name)
	if l == nil { // a file extension will do: jsonc, mts
		l = lexers.Match("x." + name)
	}
	return language(l)
}

func language(l chroma.Lexer) Language {
	if l == nil {
		l = lexers.Fallback
	}
	return Language{chroma.Coalesce(l)}
}

// Lines colours source as one continuous text, so strings and comments
// that span lines come out right, and returns it a Line for each.
func (l Language) Lines(src []string) []Line {
	lines := make([]Line, len(src))
	if len(src) == 0 {
		return lines
	}
	src = slices.Clone(src)
	for i := range src {
		src[i] = ExpandTabs(src[i])
	}
	it, err := l.lexer.Tokenise(nil, strings.Join(src, "\n")+"\n")
	if err != nil {
		for i, s := range src {
			lines[i] = L(S(s, Plain))
		}
		return lines
	}
	i := 0
	for _, tok := range it.Tokens() {
		for j, p := range strings.Split(tok.Value, "\n") {
			if j > 0 {
				i++
			}
			if i >= len(lines) {
				return lines
			}
			if p != "" {
				lines[i] = append(lines[i], S(p, tokenStyleFor(tok.Type)))
			}
		}
	}
	return lines
}

// ExpandTabs makes a tab four spaces: its width is otherwise the
// terminal's business, and code has to line up.
func ExpandTabs(s string) string { return strings.ReplaceAll(s, "\t", tabSpaces) }
