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
	"cmp"
	"context"
	"fmt"
	"frodo/corpus"
	"frodo/dictionary"
	"slices"
	"strings"

	"github.com/czcorpus/cnc-gokit/util"
	"github.com/czcorpus/mquery-common/corp"
	"github.com/rs/zerolog/log"
)

const (
	// reflexiveMeetRange is a token range of reflexive particle around the verb
	reflexiveMeetRange = 10

	sentenceStruct = "s"
)

// defaultTagset is used for corpora without configured tagset
const defaultTagset = corp.TagsetCSCNC2020

// tagsetAspectPos are tag positions of verb aspect in tagsets,
// aspect is not searched in corpora with other tagsets
var tagsetAspectPos = map[corp.SupportedTagset]int{
	corp.TagsetCSCNC2020: tagKeyAspectPos,
}

// corpusFeatures describes corpus properties affecting created CQL
type corpusFeatures struct {
	ID      string
	HasDict bool
	Attrs   []string
	Structs []string
	Tagset  corp.SupportedTagset
}

func (cf corpusFeatures) hasAttrs(attrs ...string) bool {
	for _, attr := range attrs {
		if !slices.Contains(cf.Attrs, attr) {
			return false
		}
	}
	return true
}

// cqlToken describes a single token of the query
type cqlToken struct {
	Lemma    string `json:"lemma,omitempty"`
	Sublemma string `json:"sublemma,omitempty"`
	// Pos contains all PoS values the token can have (e.g. "DT")
	Pos    string `json:"pos,omitempty"`
	Gender string `json:"gender,omitempty"`
	Aspect string `json:"aspect,omitempty"`
	// Word is set for uninflected words, they are searched by form
	Word string `json:"word,omitempty"`
}

// restrictsAspect tests whether the aspect restricts the search,
// biaspectual and unknown aspects match anything
func restrictsAspect(aspect string) bool {
	return aspect == AspectPerf || aspect == AspectImp
}

// hasSpecifier tests whether the token restricts gender or aspect
func (t cqlToken) hasSpecifier() bool {
	return t.Gender != "" || restrictsAspect(t.Aspect)
}

// cqlQuery describes the whole query, Reflexive is set for reflexive verbs
// with a single token of the verb
type cqlQuery struct {
	Tokens    []cqlToken `json:"tokens"`
	Reflexive string     `json:"reflexive,omitempty"`
}

// clone copies the query, rules may modify tokens of the original query
func (q cqlQuery) clone() cqlQuery {
	q.Tokens = slices.Clone(q.Tokens)
	return q
}

func (actions *Actions) loadCorpusFeatures(ctx context.Context, corpusId string) (corpusFeatures, error) {
	if v, ok := actions.corpusFeatures.Load(corpusId); ok {
		return v.(corpusFeatures), nil
	}
	regPath := actions.corpConf.GetFirstValidRegistry(corpusId, corpus.CorpusVariantPrimary.SubDir())
	if regPath == "" {
		return corpusFeatures{}, fmt.Errorf("registry of %s not found", corpusId)
	}
	reg, err := corpus.GetRegistry(regPath)
	if err != nil {
		return corpusFeatures{}, err
	}
	hasDict, err := CorpusDictExists(ctx, actions.db.DB(), corpusId)
	if err != nil {
		return corpusFeatures{}, err
	}
	features := corpusFeatures{ID: corpusId, HasDict: hasDict, Tagset: cmp.Or(actions.cqlTagsets[corpusId], defaultTagset)}
	for _, attr := range reg.PosAttrs {
		features.Attrs = append(features.Attrs, attr.Name)
	}
	for _, s := range reg.Structures {
		features.Structs = append(features.Structs, s.Name)
	}
	actions.corpusFeatures.Store(corpusId, features)
	return features, nil
}

// loadCQLCorpora loads features of the searched corpus and the configured
// additional corpora, corpora which cannot be loaded are skipped
func (actions *Actions) loadCQLCorpora(ctx context.Context, corpusId string) ([]corpusFeatures, error) {
	result := make([]corpusFeatures, 0, len(actions.cqlCorpora)+1)
	for _, id := range append([]string{corpusId}, actions.cqlCorpora...) {
		if id == "" || slices.ContainsFunc(result, func(v corpusFeatures) bool { return v.ID == id }) {
			continue
		}
		if err := ValidateCorpusName(id); err != nil {
			return nil, err
		}
		features, err := actions.loadCorpusFeatures(ctx, id)
		if err != nil {
			log.Warn().Err(err).Str("corpusId", id).Msg("failed to load corpus features, skipping CQL")
			continue
		}
		result = append(result, features)
	}
	return result, nil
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
// are modified by CQL rules, multi-word items use the lemmatized term,
// the base query and applied rules are recorded to the trace (if not nil)
func lexItemQuery(item LexItem, lemmatized LemmatizedTerm, trace *CQLTrace) cqlQuery {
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
	env := CQLEnv{Item: item}
	query := cqlQuery{Tokens: tokens}
	if trace == nil {
		return ApplyCQLRules(env, query, nil, cqlRules...)
	}
	trace.Query = query.clone()
	return ApplyCQLRules(env, query, &trace.Rules, cqlRules...)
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

func escapeCQL(v string) string {
	return strings.ReplaceAll(v, `"`, `\"`)
}

// tagPattern creates tag pattern of the token PoS values, gender of nouns
// and aspect of verbs are added at their tag positions (aspect only
// for tagsets with known aspect position, biaspectual verbs are not restricted)
func tagPattern(corpus corpusFeatures, token cqlToken) string {
	posPart := util.Ternary(len(token.Pos) > 1, "["+token.Pos+"]", token.Pos)
	var value string
	var position int
	switch {
	case token.Pos == PosNoun && token.Gender != "":
		value = util.Ternary(token.Gender == tagGenderMasc, "[MI]", token.Gender)
		position = tagKeyGenderPos
	case token.Pos == PosVerb && restrictsAspect(token.Aspect):
		value = token.Aspect
		position = tagsetAspectPos[corpus.Tagset]
	}
	if position == 0 {
		return posPart + ".*"
	}
	return posPart + strings.Repeat(".", position-2) + value + ".*"
}

// tokenCQL creates query of a single token, sublemma is used if the corpus supports it
func tokenCQL(corpus corpusFeatures, token cqlToken) string {
	expr := make([]string, 0, 3)
	if token.Word != "" {
		expr = append(expr, fmt.Sprintf(`word=="%s"`, escapeCQL(token.Word)))
	} else {
		expr = append(expr, fmt.Sprintf(`lemma=="%s"`, escapeCQL(token.Lemma)))
		if corpus.hasAttrs("sublemma") {
			expr = append(expr, fmt.Sprintf(`sublemma=="%s"`, escapeCQL(token.Sublemma)))
		}
	}
	if token.Pos != "" && corpus.hasAttrs("tag") {
		expr = append(expr, fmt.Sprintf(`tag="%s"`, tagPattern(corpus, token)))
	}
	return "[" + strings.Join(expr, " & ") + "]"
}

// reflexiveCQL creates query of the reflexive verb, the particle may be anywhere
// in the sentence, corpus attributes decide how the query looks like
func reflexiveCQL(corpus corpusFeatures, verb cqlToken, particle string) string {
	verbQuery := tokenCQL(corpus, verb)
	if corpus.hasAttrs("verbform") {
		return fmt.Sprintf(
			`%s & verbform=".+_%[2]ss?|.+_%[2]ss?_.+"]`,
			strings.TrimSuffix(verbQuery, "]"),
			particle,
		)
	}

	var particleQuery string
	withSublemma := corpus.hasAttrs("sublemma")
	parentAttr := util.Ternary(withSublemma, "p_sublemma", "p_lemma")
	if corpus.hasAttrs("sword", "afun", parentAttr) {
		particleQuery = fmt.Sprintf(
			`[sword=="%s" & afun="Aux." & %s=="%s"]`,
			particle,
			parentAttr,
			escapeCQL(util.Ternary(withSublemma, verb.Sublemma, verb.Lemma)),
		)
	} else {
		particleQuery = fmt.Sprintf(`[word=="%s" & tag="P7.*"]`, particle)
	}
	query := fmt.Sprintf(
		"(meet %s %s -%d %d)",
		verbQuery,
		particleQuery,
		reflexiveMeetRange,
		reflexiveMeetRange,
	)
	if slices.Contains(corpus.Structs, sentenceStruct) {
		query += fmt.Sprintf(" within <%s/>", sentenceStruct)
	}
	return query
}

func queryCQL(corpus corpusFeatures, query cqlQuery) string {
	if query.Reflexive != "" {
		return reflexiveCQL(corpus, query.Tokens[0], query.Reflexive)
	}
	var ans strings.Builder
	for _, token := range query.Tokens {
		ans.WriteString(tokenCQL(corpus, token))
	}
	return ans.String()
}

// createCQL creates CQL query for each of the corpora, the query is modified
// by corpus CQL rules using the corpus dictionary match (if available),
// corpus aliases get a copy of CQL of their target corpus,
// corpora are recorded to the trace (if not nil)
func (actions *Actions) createCQL(corpora []corpusFeatures, query cqlQuery, dictMatches map[string]dictMatch, trace *CQLTrace) map[string]string {
	result := make(map[string]string, len(corpora)+len(actions.cqlCorpusAliases))
	corpusTraces := make(map[string]CQLCorpusTrace, len(corpora)+len(actions.cqlCorpusAliases))
	for _, corpus := range corpora {
		match, searched := dictMatches[corpus.ID]
		_, singleToken := dictQueryToken(query)
		corpusTrace := newCQLCorpusTrace(match, searched && singleToken)
		env := CQLCorpusEnv{Corpus: corpus, Match: match}
		result[corpus.ID] = queryCQL(corpus, ApplyCQLCorpusRules(env, query, &corpusTrace.Rules, cqlCorpusRules...))
		corpusTraces[corpus.ID] = corpusTrace
	}
	for alias, target := range actions.cqlCorpusAliases {
		if cql, ok := result[target]; ok {
			result[alias] = cql
			corpusTraces[alias] = CQLCorpusTrace{AliasOf: target}
		}
	}
	if trace != nil {
		trace.Corpora = corpusTraces
	}
	return result
}
