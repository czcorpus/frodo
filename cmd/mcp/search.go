// Copyright 2026 Tomas Machalek <tomas.machalek@gmail.com>
// Copyright 2026 Charles University, Faculty of Arts,
//                Institute of the Czech National Corpus
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/agnivade/levenshtein"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// matchKind describes how well a value matched a query.
// Higher is better.
type matchKind int

const (
	matchNone matchKind = iota
	matchFuzzy
	matchSubstring
	matchPrefix
	matchWord
	matchExact
)

func (m matchKind) String() string {
	switch m {
	case matchExact:
		return "exact"
	case matchWord:
		return "word"
	case matchPrefix:
		return "prefix"
	case matchSubstring:
		return "substring"
	case matchFuzzy:
		return "fuzzy"
	}
	return "none"
}

// normalize lowercases a string and removes diacritics
// (e.g. "Čapek" => "capek") so searching is insensitive to both.
func normalize(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	ans, _, err := transform.String(t, s)
	if err != nil {
		ans = s
	}
	return strings.ToLower(ans)
}

// tokenize splits an already normalized string into alphanumeric tokens
func tokenize(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// searchQuery is a preprocessed user query
type searchQuery struct {
	raw    string
	joined string // normalized tokens joined by a single space
	tokens []string
}

// newSearchQuery preprocesses a raw query. Single-character tokens
// (typically initials like "J. K. Rowling") are dropped as long as at least
// one longer token remains, because the data may store names in a different
// form (e.g. "Rowling, Joanne K.").
func newSearchQuery(raw string) searchQuery {
	all := tokenize(normalize(raw))
	var long []string
	for _, t := range all {
		if len([]rune(t)) > 1 && !slices.Contains(long, t) {
			long = append(long, t)
		}
	}
	tokens := long
	if len(tokens) == 0 {
		tokens = all
	}
	return searchQuery{
		raw:    raw,
		joined: strings.Join(all, " "),
		tokens: tokens,
	}
}

func (q searchQuery) isEmpty() bool {
	return len(q.tokens) == 0
}

// fuzzyTolerance returns max. allowed edit distance for a query token
func fuzzyTolerance(token string) int {
	n := len([]rune(token))
	switch {
	case n < 4:
		return 0
	case n <= 6:
		return 1
	default:
		return 2
	}
}

// matchValue evaluates how a (normalized) value matches the query.
// If allowFuzzy is false, matchFuzzy is never returned.
func (q searchQuery) matchValue(normValue string, allowFuzzy bool) matchKind {
	if q.isEmpty() {
		return matchNone
	}
	valTokens := tokenize(normValue)
	if strings.Join(valTokens, " ") == q.joined {
		return matchExact
	}
	allWords, allPrefixes, allSubstr := true, true, true
	for _, qt := range q.tokens {
		if !strings.Contains(normValue, qt) {
			allSubstr = false
			allPrefixes = false
			allWords = false
			break
		}
		isWord, isPrefix := false, false
		for _, vt := range valTokens {
			if vt == qt {
				isWord = true
				isPrefix = true
				break
			}
			if strings.HasPrefix(vt, qt) {
				isPrefix = true
			}
		}
		allWords = allWords && isWord
		allPrefixes = allPrefixes && isPrefix
	}
	switch {
	case allWords:
		return matchWord
	case allPrefixes:
		return matchPrefix
	case allSubstr:
		return matchSubstring
	}
	if !allowFuzzy {
		return matchNone
	}
	for _, qt := range q.tokens {
		tol := fuzzyTolerance(qt)
		if tol == 0 {
			return matchNone
		}
		found := false
		for _, vt := range valTokens {
			if abs(len(vt)-len(qt)) > tol*2 { // len() in bytes - just a cheap pre-filter
				continue
			}
			if levenshtein.ComputeDistance(qt, vt) <= tol {
				found = true
				break
			}
		}
		if !found {
			return matchNone
		}
	}
	return matchFuzzy
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// -----------------

// splitStructAttr converts a database column name (e.g. `doc_author`)
// to a structure and an attribute name (`doc`, `author`). Similarly
// to vert-tagextract, we rely on the fact that structure names
// do not contain an underscore.
func splitStructAttr(col string) (string, string) {
	s, a, found := strings.Cut(col, "_")
	if !found {
		return "", col
	}
	return s, a
}

// colToAttr converts a db column name (`doc_author`) to
// the Manatee notation (`doc.author`)
func colToAttr(col string) string {
	s, a := splitStructAttr(col)
	if s == "" {
		return a
	}
	return s + "." + a
}

var cqlRegexpSpecial = regexp.MustCompile(`[\\.+*?()|\[\]{}^$"]`)

// escapeCQLValue escapes a value so it can be used as a literal
// within a CQL attribute expression (which is a regular expression).
func escapeCQLValue(v string) string {
	return cqlRegexpSpecial.ReplaceAllString(v, `\$0`)
}

// cqlWithin creates a CQL `within` expression
// matching a concrete structural attribute value.
func cqlWithin(col, value string) string {
	s, a := splitStructAttr(col)
	return fmt.Sprintf(`within <%s %s="%s" />`, s, a, escapeCQLValue(value))
}
