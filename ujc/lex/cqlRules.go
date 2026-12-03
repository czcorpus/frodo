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
	"slices"
	"strings"

	"github.com/czcorpus/cnc-gokit/util"
)

const (
	// posUninflectedNA are corpus PoS values of uninflected nouns and adjectives
	posUninflectedNA = "NAF"

	// posPredicative are PoS values of predicatives (e.g. "bílo", "dusno")
	posPredicative = "DN"
)

// predicativeEndings are word endings of predicatives
var predicativeEndings = []string{"o", "e", "ě"}

// CQLEnv holds data of the lex item the query is created for
type CQLEnv struct {
	Item       LexItem
	Lemmatized LemmatizedTerm
}

func (env CQLEnv) words() []string {
	return strings.Fields(env.Item.Key.Lemma)
}

func (env CQLEnv) isSingleWord() bool {
	return len(env.words()) == 1
}

// CQLRule modifies the query of the lex item, rules do not depend on corpus
type CQLRule func(env CQLEnv, query cqlQuery) cqlQuery

// rules applied to the query of lex items, the order matters
var cqlRules = []CQLRule{
	Reflexive__SplitParticle,
	DTIJCR__Undistinguished,
	NA__Uninflected,
	Predicative__DN,
	Uninflected__SearchByForm,
	Noun__Gender,
	Verb__Aspect,
}

// CQLCorpusEnv holds data of the corpus the query is created for,
// Match is the query found in the corpus dictionary (if available)
type CQLCorpusEnv struct {
	Corpus corpusFeatures
	Match  dictMatch
}

// CQLCorpusRule modifies the query for the corpus
type CQLCorpusRule func(env CQLCorpusEnv, query cqlQuery) cqlQuery

// rules applied to the query for each corpus, the order matters
var cqlCorpusRules = []CQLCorpusRule{
	Dict__Restrict,
}

// ApplyCQLRules applies rules to the query
func ApplyCQLRules(env CQLEnv, query cqlQuery, rules ...CQLRule) cqlQuery {
	for _, rule := range rules {
		query = rule(env, query)
	}
	return query
}

// ApplyCQLCorpusRules applies rules to the query
func ApplyCQLCorpusRules(env CQLCorpusEnv, query cqlQuery, rules ...CQLCorpusRule) cqlQuery {
	for _, rule := range rules {
		query = rule(env, query)
	}
	return query
}

// Reflexive__SplitParticle searches reflexive verbs ("smát se") as a verb
// with a reflexive particle, which may be anywhere in the sentence
func Reflexive__SplitParticle(env CQLEnv, query cqlQuery) cqlQuery {
	words := env.words()
	if env.Item.Key.Pos != PosVerb || len(words) != 2 || !slices.Contains(reflexiveParticles, words[1]) {
		return query
	}
	verb := query.Tokens[0]
	verb.Pos = PosVerb
	return cqlQuery{Tokens: []cqlToken{verb}, Reflexive: words[1]}
}

// DTIJCR__Undistinguished searches [DTIJCR] words undifferentiated as [DTIJCR]
func DTIJCR__Undistinguished(env CQLEnv, query cqlQuery) cqlQuery {
	pos := env.Item.Key.Pos
	if env.isSingleWord() && pos != "" && strings.Contains(PosDTIJCR, pos) {
		query.Tokens[0].Pos = PosDTIJCR
	}
	return query
}

// NA__Uninflected searches uninflected nouns and adjectives as [NAF]
func NA__Uninflected(env CQLEnv, query cqlQuery) cqlQuery {
	key := env.Item.Key
	if env.isSingleWord() && key.Uninflected == UninflectedTrue && (key.Pos == PosNoun || key.Pos == PosAdj) {
		query.Tokens[0].Pos = posUninflectedNA
	}
	return query
}

// Predicative__DN searches predicatives (adverbs and uninflected nouns
// ending with -o, -e, -ě, e.g. "dusno", "bílo") also as [DN]
func Predicative__DN(env CQLEnv, query cqlQuery) cqlQuery {
	key := env.Item.Key
	isCandidate := key.Pos == PosAdv || key.Pos == PosNoun && key.Uninflected == UninflectedTrue
	isPredicative := isCandidate && slices.ContainsFunc(predicativeEndings, func(v string) bool {
		return strings.HasSuffix(key.Lemma, v)
	})
	if env.isSingleWord() && isPredicative {
		query.Tokens[0].Pos = mergePos(query.Tokens[0].Pos, posPredicative)
	}
	return query
}

// Uninflected__SearchByForm searches uninflected words by their form
func Uninflected__SearchByForm(env CQLEnv, query cqlQuery) cqlQuery {
	if env.Item.Key.Uninflected != UninflectedTrue || query.Reflexive != "" {
		return query
	}
	for i, word := range env.words() {
		query.Tokens[i].Word = word
	}
	return query
}

// Noun__Gender searches nouns with their gender
func Noun__Gender(env CQLEnv, query cqlQuery) cqlQuery {
	if env.isSingleWord() && env.Item.Key.Pos == PosNoun && env.Item.Key.Gender != GenderUnknown {
		query.Tokens[0].Gender = corpusSpecifier(env.Item.Key)
	}
	return query
}

// Verb__Aspect searches verbs (including reflexive ones) with their aspect
func Verb__Aspect(env CQLEnv, query cqlQuery) cqlQuery {
	if len(query.Tokens) == 1 && env.Item.Key.Pos == PosVerb {
		query.Tokens[0].Aspect = env.Item.Key.Aspect
	}
	return query
}

// Dict__Restrict restricts a single-token query to entries found in the corpus dictionary,
// PoS values are narrowed to the found ones and restrictions removed to find
// the entries are removed from the query too, the corpus lemma is used
// (e.g. sublemma "děd" has lemma "děda")
func Dict__Restrict(env CQLCorpusEnv, query cqlQuery) cqlQuery {
	if len(query.Tokens) != 1 || len(env.Match.Entries) == 0 {
		return query
	}
	token := query.Tokens[0]
	switch env.Match.Level {
	case dictLevelPos:
		token.Gender, token.Aspect = "", ""
	case dictLevelAny:
		token.Pos, token.Gender, token.Aspect = "", "", ""
	}
	var pos string
	for _, entry := range env.Match.Entries {
		pos = mergePos(pos, entry.PoS)
	}
	// keep the PoS order of the original token
	token.Pos = strings.Map(func(r rune) rune {
		return util.Ternary(strings.ContainsRune(pos, r), r, -1)
	}, token.Pos)
	token.Lemma = env.Match.Entries[0].Lemma
	query.Tokens = []cqlToken{token}
	return query
}
