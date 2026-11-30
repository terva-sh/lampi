package recall

import (
	"strings"
	"unicode/utf8"
)

// QueryMaxTerms caps the terms one query may hold, which bounds the
// FTS5 expression and the zero-hit probes.
const QueryMaxTerms = 16

// queryTerm is one term of a search query. Text is matched as a
// case-insensitive substring of an event's text, whatever it holds:
// quotes, OR, * and : inside it are literal.
type queryTerm struct {
	Text    string
	Phrase  bool // written in "quotes"
	Exclude bool // written -term or -"phrase"
}

// short reports whether the trigram index cannot match t: it is
// checked with a substring test on the rows the long terms matched.
func (t queryTerm) short() bool {
	return utf8.RuneCountInString(t.Text) < QueryMinRunes
}

// querySpace reports whether r separates terms: ASCII whitespace only,
// so a no-break or other Unicode space pasted inside a message stays
// literal text, as the index stores it.
func querySpace(r rune) bool {
	switch r {
	case ' ', '\t', '\n', '\r', '\v', '\f':
		return true
	}
	return false
}

// parseQuery splits q into terms (TKT-01M3S9TWEKE9REXY3E7176JE2F).
//
//   - Whitespace separates terms, and every term must match within one
//     event.
//   - "…" at the start of a term is an exact phrase that may hold
//     spaces. An unclosed quote runs to the end; an empty phrase is
//     ignored.
//   - -term excludes term when it is at least QueryMinRunes long, and
//     -"phrase" excludes the phrase. A shorter -x, such as -v, and a
//     term that starts with --, such as --force, are literal, so flags
//     stay searchable.
//
// It fails, naming q, when no term is a positive one of at least
// QueryMinRunes, or when there are more than QueryMaxTerms.
func parseQuery(q string) ([]queryTerm, error) {
	if len(q) > QueryMaxBytes || !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
		return nil, invalid("q")
	}
	var terms []queryTerm
	rs := []rune(q)
	for i := 0; i < len(rs); {
		if querySpace(rs[i]) {
			i++
			continue
		}
		start := i
		var t queryTerm
		if rs[i] == '-' && i+1 < len(rs) && rs[i+1] == '"' {
			t.Exclude = true
			i++
		}
		phrase := false
		if rs[i] == '"' {
			end := i + 1
			for end < len(rs) && rs[end] != '"' {
				end++
			}
			// A phrase ends at its closing quote and a space. With more
			// text after the quote, as in "foo"bar or "go test"ing, the
			// whole run, quotes and spaces included, is one literal word;
			// with a leading minus, -"foo"bar, that word is excluded.
			if end+1 >= len(rs) || querySpace(rs[end+1]) {
				phrase = true
				t.Phrase = true
				t.Text = strings.TrimFunc(string(rs[i+1:min(end, len(rs))]), querySpace)
				i = end + 1
				if t.Text == "" {
					continue
				}
			} else {
				i = end + 1
			}
		} else {
			i = start
		}
		if !phrase {
			for i < len(rs) && !querySpace(rs[i]) {
				i++
			}
			word := string(rs[start:i])
			if rest, ok := strings.CutPrefix(word, "-"); ok && !strings.HasPrefix(rest, "-") && utf8.RuneCountInString(rest) >= QueryMinRunes {
				t.Exclude, word = true, rest
			}
			t.Text = word
		}
		terms = append(terms, t)
	}
	if len(terms) > QueryMaxTerms {
		return nil, invalid("q")
	}
	for _, t := range terms {
		if !t.Exclude && !t.short() {
			return terms, nil
		}
	}
	return nil, invalid("q")
}

// ftsMatch is the FTS5 expression for the terms the trigram index can
// match: every positive long term, minus every excluded long one. It is
// empty when no term is long and positive.
func ftsMatch(terms []queryTerm) string {
	var pos, neg []string
	for _, t := range terms {
		if t.short() {
			continue
		}
		if t.Exclude {
			neg = append(neg, ftsLiteral(t.Text))
		} else {
			pos = append(pos, ftsLiteral(t.Text))
		}
	}
	if len(pos) == 0 {
		return ""
	}
	expr := "(" + strings.Join(pos, " AND ") + ")"
	for _, n := range neg {
		expr += " NOT " + n
	}
	return expr
}

// likePattern is a LIKE pattern that matches text as a substring, with
// LIKE's wildcards escaped by a backslash.
func likePattern(text string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(text) + "%"
}
