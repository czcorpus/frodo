// Copyright 2026 Martin Zimandl <martin.zimandl@gmail.com>
// Copyright 2026 Institute of the Czech National Corpus,
// Faculty of Arts, Charles University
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

package lex

import (
	"frodo/dictionary"
	"strings"

	"github.com/czcorpus/cnc-gokit/util"
)

// cqlToken describes a single token of the query
type cqlToken struct {
	Lemma    string
	Sublemma string
	// Pos contains all PoS values the token can have (e.g. "DT")
	Pos    string
	Gender string
	Aspect string
	// Word is set for uninflected words, they are searched by form
	Word string
}

// hasSpecifier tests whether the token restricts gender or aspect
// (biaspectual verbs are not restricted)
func (t cqlToken) hasSpecifier() bool {
	return t.Gender != "" || t.Aspect == AspectPerf || t.Aspect == AspectImp
}

// cqlQuery describes the whole query, Reflexive is set for reflexive verbs
// with a single token of the verb
type cqlQuery struct {
	Tokens    []cqlToken
	Reflexive string
}

// mergePos adds PoS values of `other` missing in `pos`
func mergePos(pos, other string) string {
	for _, v := range other {
		if !strings.ContainsRune(pos, v) {
			pos += string(v)
		}
	}
	return pos
}

// lexItemQuery creates query description of the lex item, base tokens
// are modified by CQL rules, multi-word items use the lemmatized term
func lexItemQuery(item LexItem, lemmatized LemmatizedTerm) cqlQuery {
	words := strings.Fields(item.Key.Lemma)
	var tokens []cqlToken
	if len(words) == 1 {
		tokens = []cqlToken{{Lemma: item.Key.Lemma, Sublemma: item.Key.Lemma, Pos: item.Key.Pos}}

	} else {
		lemmas := strings.Fields(lemmatized.Lemma)
		sublemmas := strings.Fields(lemmatized.Sublemma)
		tokens = make([]cqlToken, len(words))
		for i, word := range words {
			tokens[i] = cqlToken{Lemma: fieldAt(lemmas, i, word), Sublemma: fieldAt(sublemmas, i, word)}
		}
	}
	env := CQLEnv{Item: item, Lemmatized: lemmatized}
	return ApplyCQLRules(env, cqlQuery{Tokens: tokens}, cqlRules...)
}

// corpusEntryQuery creates query description of the corpus entry
// (with a single sublemma) which has no lexicon counterpart
func corpusEntryQuery(entry dictionary.Lemma) cqlQuery {
	lemmas := strings.Fields(entry.Lemma)
	sublemmas := strings.Fields(entry.Sublemmas[0].Value)
	pos := strings.Fields(entry.PoS)
	tokens := make([]cqlToken, len(lemmas))
	for i, lemma := range lemmas {
		tokens[i] = cqlToken{
			Lemma:    lemma,
			Sublemma: fieldAt(sublemmas, i, lemma),
			Pos:      fieldAt(pos, i, ""),
		}
	}
	if len(tokens) == 1 {
		specifier := tagKeyToSpecifier(entry)
		tokens[0].Gender = util.Ternary(entry.PoS == PosNoun, specifier, "")
		tokens[0].Aspect = util.Ternary(entry.PoS == PosVerb, specifier, "")
	}
	return cqlQuery{Tokens: tokens}
}
