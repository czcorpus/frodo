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
	"testing"

	"github.com/czcorpus/mquery-common/corp"
	"github.com/stretchr/testify/assert"
)

var (
	basicCorpus = corpusFeatures{
		ID:      "basic",
		Attrs:   []string{"word", "lemma", "sublemma", "tag"},
		Structs: []string{"doc", "s"},
	}
	syntaxCorpus = corpusFeatures{
		ID:      "syntax",
		Attrs:   []string{"word", "sword", "lemma", "sublemma", "tag", "afun", "p_lemma", "p_sublemma"},
		Structs: []string{"doc", "s"},
	}
	syntaxLemmaCorpus = corpusFeatures{
		ID:      "syntaxLemma",
		Attrs:   []string{"word", "sword", "lemma", "tag", "afun", "p_lemma"},
		Structs: []string{"doc", "s"},
	}
	lemmaCorpus = corpusFeatures{
		ID:      "lemma",
		Attrs:   []string{"word", "lemma", "tag"},
		Structs: []string{"doc", "s"},
	}
	verbformCorpus = corpusFeatures{
		ID:    "verbform",
		Attrs: []string{"word", "lemma", "sublemma", "tag", "verbform"},
	}
	tagsetCorpus = corpusFeatures{
		ID:      "tagset",
		Attrs:   []string{"word", "lemma", "sublemma", "tag"},
		Structs: []string{"doc", "s"},
		Tagset:  corp.TagsetCSCNC2020,
	}
)

// applyRule applies the rule to the base query of a single-word lex key
func applyRule(rule CQLRule, key LexKey) cqlToken {
	query := cqlQuery{Tokens: []cqlToken{{Lemma: key.Lemma, Sublemma: key.Lemma, Pos: key.Pos}}}
	return rule(CQLEnv{Item: LexItem{Key: key}}, query).Tokens[0]
}

func TestDTIJCRUndistinguished(t *testing.T) {
	assert.Equal(t, "DTIJCR", applyRule(DTIJCR__Undistinguished, LexKey{Lemma: "jen", Pos: PosDTIJ}).Pos)
	assert.Equal(t, "DTIJCR", applyRule(DTIJCR__Undistinguished, LexKey{Lemma: "kromě", Pos: PosDTIJCR}).Pos)
	assert.Equal(t, "DTIJCR", applyRule(DTIJCR__Undistinguished, LexKey{Lemma: "už", Pos: PosAdv}).Pos)
	assert.Equal(t, "DTIJCR", applyRule(DTIJCR__Undistinguished, LexKey{Lemma: "v", Pos: PosPrep}).Pos)
	assert.Equal(t, "NC", applyRule(DTIJCR__Undistinguished, LexKey{Lemma: "tisíc", Pos: "NC"}).Pos)
	assert.Equal(t, "V", applyRule(DTIJCR__Undistinguished, LexKey{Lemma: "dělat", Pos: PosVerb}).Pos)
}

func TestNAUninflected(t *testing.T) {
	assert.Equal(t, "NAF", applyRule(NA__Uninflected, LexKey{Lemma: "bossa", Pos: PosNoun, Uninflected: UninflectedTrue}).Pos)
	assert.Equal(t, "NAF", applyRule(NA__Uninflected, LexKey{Lemma: "fajn", Pos: PosAdj, Uninflected: UninflectedTrue}).Pos)
	assert.Equal(t, "N", applyRule(NA__Uninflected, LexKey{Lemma: "město", Pos: PosNoun}).Pos)
}

func TestPredicativeDN(t *testing.T) {
	assert.Equal(t, "DN", applyRule(Predicative__DN, LexKey{Lemma: "dusno", Pos: PosAdv}).Pos)
	assert.Equal(t, "ND", applyRule(Predicative__DN, LexKey{Lemma: "bílo", Pos: PosNoun, Uninflected: UninflectedTrue}).Pos)
	assert.Equal(t, "N", applyRule(Predicative__DN, LexKey{Lemma: "město", Pos: PosNoun}).Pos)
	assert.Equal(t, "D", applyRule(Predicative__DN, LexKey{Lemma: "už", Pos: PosAdv}).Pos)
}

func TestVerbAspect(t *testing.T) {
	assert.Equal(t, "P", applyRule(Verb__Aspect, LexKey{Lemma: "udělat", Pos: PosVerb, Aspect: AspectPerf}).Aspect)
	assert.Equal(t, "", applyRule(Verb__Aspect, LexKey{Lemma: "město", Pos: PosNoun}).Aspect)

	query := lexItemQuery(
		LexItem{Key: LexKey{Lemma: "modlit se", Pos: PosVerb, Aspect: AspectImp}},
		LemmatizedTerm{Term: "modlit se", Lemma: "modlit se", Sublemma: "modlit se"},
		nil,
	)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{{Lemma: "modlit", Sublemma: "modlit", Pos: "V", Aspect: "I"}}, Reflexive: "se"}, query)
}

func TestCQLRulesOrder(t *testing.T) {
	pos := func(key LexKey) string {
		return lexItemQuery(LexItem{Key: key}, LemmatizedTerm{}, nil).Tokens[0].Pos
	}
	assert.Equal(t, "DTIJCRN", pos(LexKey{Lemma: "dusno", Pos: PosAdv}))
	assert.Equal(t, "NAFD", pos(LexKey{Lemma: "bílo", Pos: PosNoun, Uninflected: UninflectedTrue}))
}

func TestLexItemQuery(t *testing.T) {
	query := lexItemQuery(
		LexItem{Key: LexKey{Lemma: "žena", Pos: PosNoun, Gender: GenderFem}},
		LemmatizedTerm{},
		nil,
	)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{{Lemma: "žena", Sublemma: "žena", Pos: "N", Gender: "F"}}}, query)

	query = lexItemQuery(
		LexItem{Key: LexKey{Lemma: "fajn", Pos: PosAdj, Uninflected: UninflectedTrue}},
		LemmatizedTerm{},
		nil,
	)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{{Lemma: "fajn", Sublemma: "fajn", Pos: "NAF", Word: "fajn"}}}, query)

	query = lexItemQuery(
		LexItem{Key: LexKey{Lemma: "smát se", Pos: PosVerb}},
		LemmatizedTerm{Term: "smát se", Lemma: "smát se", Sublemma: "smát se"},
		nil,
	)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{{Lemma: "smát", Sublemma: "smát", Pos: "V"}}, Reflexive: "se"}, query)

	query = lexItemQuery(
		LexItem{Key: LexKey{Lemma: "po anglicku", Pos: PosAdv}},
		LemmatizedTerm{Term: "po anglicku", Lemma: "po anglicky", Sublemma: "po anglicku"},
		nil,
	)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{
		{Lemma: "po", Sublemma: "po"},
		{Lemma: "anglicky", Sublemma: "anglicku"},
	}}, query)

	query = lexItemQuery(
		LexItem{Key: LexKey{Lemma: "bossa nova", Pos: PosNoun, Uninflected: UninflectedTrue}},
		LemmatizedTerm{Term: "bossa nova", Lemma: "bossa nova", Sublemma: "bossa nova"},
		nil,
	)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{
		{Lemma: "bossa", Sublemma: "bossa", Word: "bossa"},
		{Lemma: "nova", Sublemma: "nova", Word: "nova"},
	}}, query)
}

func TestLexItemQueryMissingLemmatization(t *testing.T) {
	query := lexItemQuery(LexItem{Key: LexKey{Lemma: "do čista", Pos: PosAdv}}, LemmatizedTerm{}, nil)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{
		{Lemma: "do", Sublemma: "do"},
		{Lemma: "čista", Sublemma: "čista"},
	}}, query)
}

func TestCorpusEntryQuery(t *testing.T) {
	query := corpusEntryQuery(dictionary.Lemma{
		Lemma:     "pes",
		PoS:       "N",
		TagKey:    "N-Y------------",
		Sublemmas: []dictionary.Sublemma{{Value: "pes"}},
	})
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{{Lemma: "pes", Sublemma: "pes", Pos: "N", Gender: "Y"}}}, query)
}

func TestCorpusEntryQueryVerb(t *testing.T) {
	query := corpusEntryQuery(dictionary.Lemma{
		Lemma:     "udělat",
		PoS:       "V",
		TagKey:    "V-----------P--",
		Sublemmas: []dictionary.Sublemma{{Value: "udělat"}},
	})
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{{Lemma: "udělat", Sublemma: "udělat", Pos: "V", Aspect: "P"}}}, query)
}

func TestTagPatternAspect(t *testing.T) {
	token := cqlToken{Lemma: "udělat", Sublemma: "udělat", Pos: "V", Aspect: "P"}
	assert.Equal(t, `[lemma=="udělat" & sublemma=="udělat" & tag="V...........P.*"]`, tokenCQL(tagsetCorpus, token))
	assert.Equal(t, `[lemma=="udělat" & sublemma=="udělat" & tag="V.*"]`, tokenCQL(basicCorpus, token))

	token.Aspect = AspectBoth
	assert.Equal(t, `[lemma=="udělat" & sublemma=="udělat" & tag="V.*"]`, tokenCQL(tagsetCorpus, token))

	token = cqlToken{Lemma: "pes", Sublemma: "pes", Pos: "N", Gender: "Y"}
	assert.Equal(t, `[lemma=="pes" & sublemma=="pes" & tag="N.[MI].*"]`, tokenCQL(tagsetCorpus, token))
}

func TestTokenCQL(t *testing.T) {
	token := cqlToken{Lemma: "pes", Sublemma: "pes", Pos: "N", Gender: "Y"}
	assert.Equal(t, `[lemma=="pes" & sublemma=="pes" & tag="N.[MI].*"]`, tokenCQL(basicCorpus, token))
	assert.Equal(t, `[lemma=="pes" & tag="N.[MI].*"]`, tokenCQL(lemmaCorpus, token))

	token = cqlToken{Lemma: "už", Sublemma: "už", Pos: "DT"}
	assert.Equal(t, `[lemma=="už" & tag="[DT].*"]`, tokenCQL(lemmaCorpus, token))

	token = cqlToken{Lemma: "fajn", Sublemma: "fajn", Pos: "AF", Word: "fajn"}
	assert.Equal(t, `[word=="fajn" & tag="[AF].*"]`, tokenCQL(basicCorpus, token))

	token = cqlToken{Lemma: `a"b`, Sublemma: `a"b`}
	assert.Equal(t, `[lemma=="a\"b"]`, tokenCQL(corpusFeatures{Attrs: []string{"lemma"}}, token))
}

func TestQueryCQLSequence(t *testing.T) {
	query := cqlQuery{Tokens: []cqlToken{
		{Lemma: "po", Sublemma: "po"},
		{Lemma: "anglicky", Sublemma: "anglicku"},
	}}
	assert.Equal(t, `[lemma=="po"][lemma=="anglicky"]`, queryCQL(lemmaCorpus, query))
	assert.Equal(
		t,
		`[lemma=="po" & sublemma=="po"][lemma=="anglicky" & sublemma=="anglicku"]`,
		queryCQL(basicCorpus, query),
	)
}

func TestQueryCQLReflexive(t *testing.T) {
	query := cqlQuery{Tokens: []cqlToken{{Lemma: "brousit", Sublemma: "brousit", Pos: "V"}}, Reflexive: "si"}
	assert.Equal(
		t,
		`[lemma=="brousit" & sublemma=="brousit" & tag="V.*" & verbform=".+_sis?|.+_sis?_.+"]`,
		queryCQL(verbformCorpus, query),
	)
	assert.Equal(
		t,
		`(meet [lemma=="brousit" & sublemma=="brousit" & tag="V.*"] `+
			`[sword=="si" & afun="Aux." & p_sublemma=="brousit"] -10 10) within <s/>`,
		queryCQL(syntaxCorpus, query),
	)
	assert.Equal(
		t,
		`(meet [lemma=="brousit" & tag="V.*"] [sword=="si" & afun="Aux." & p_lemma=="brousit"] -10 10) within <s/>`,
		queryCQL(syntaxLemmaCorpus, query),
	)
	assert.Equal(
		t,
		`(meet [lemma=="brousit" & tag="V.*"] [word=="si" & tag="P7.*"] -10 10) within <s/>`,
		queryCQL(lemmaCorpus, query),
	)
}

func TestDictRestrict(t *testing.T) {
	token := cqlToken{Lemma: "Lurdy", Sublemma: "Lurdy", Pos: "NAF", Gender: "F"}
	entries := []dictionary.Lemma{{Lemma: "Lurdy", PoS: "N"}}
	restrict := func(level dictLevel) cqlToken {
		env := CQLCorpusEnv{Corpus: basicCorpus, Match: dictMatch{Level: level, Entries: entries}}
		return Dict__Restrict(env, cqlQuery{Tokens: []cqlToken{token}}).Tokens[0]
	}
	assert.Equal(t, cqlToken{Lemma: "Lurdy", Sublemma: "Lurdy", Pos: "N", Gender: "F"}, restrict(dictLevelTags))
	assert.Equal(t, cqlToken{Lemma: "Lurdy", Sublemma: "Lurdy", Pos: "N"}, restrict(dictLevelPos))
	assert.Equal(t, cqlToken{Lemma: "Lurdy", Sublemma: "Lurdy"}, restrict(dictLevelAny))

	// sublemma of a different corpus lemma
	entries = []dictionary.Lemma{{Lemma: "děda", PoS: "N"}}
	token = cqlToken{Lemma: "děd", Sublemma: "děd", Pos: "N", Gender: "M"}
	assert.Equal(t, cqlToken{Lemma: "děda", Sublemma: "děd", Pos: "N", Gender: "M"}, restrict(dictLevelTags))

	// not found, query is not changed
	env := CQLCorpusEnv{Corpus: basicCorpus}
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{token}}, Dict__Restrict(env, cqlQuery{Tokens: []cqlToken{token}}))
}

func TestCreateCQL(t *testing.T) {
	actions := &Actions{cqlCorpusAliases: map[string]string{"basicCopy": "basic", "missingCopy": "missing"}}
	query := cqlQuery{Tokens: []cqlToken{{Lemma: "Lurdy", Sublemma: "Lurdy", Pos: "N", Gender: "F"}}}
	cql := actions.createCQL(
		[]corpusFeatures{basicCorpus, lemmaCorpus},
		query,
		map[string]dictMatch{"basic": {Level: dictLevelPos, Entries: []dictionary.Lemma{{Lemma: "Lurdy", PoS: "N"}}}},
		nil,
	)
	assert.Equal(t, map[string]string{
		"basic":     `[lemma=="Lurdy" & sublemma=="Lurdy" & tag="N.*"]`,
		"basicCopy": `[lemma=="Lurdy" & sublemma=="Lurdy" & tag="N.*"]`,
		"lemma":     `[lemma=="Lurdy" & tag="N.F.*"]`,
	}, cql)
}

func TestLexItemQueryTrace(t *testing.T) {
	var trace CQLTrace
	query := lexItemQuery(
		LexItem{Key: LexKey{Lemma: "kupé", Pos: PosNoun, Gender: GenderNeut, Uninflected: UninflectedTrue}},
		LemmatizedTerm{},
		&trace,
	)
	assert.Equal(t, cqlQuery{Tokens: []cqlToken{{Lemma: "kupé", Sublemma: "kupé", Pos: "N"}}}, trace.Query)
	assert.Equal(t, []CQLTraceStep{
		{Rule: "NA__Uninflected", Query: cqlQuery{Tokens: []cqlToken{{Lemma: "kupé", Sublemma: "kupé", Pos: "NAF"}}}},
		{Rule: "Uninflected__SearchByForm", Query: cqlQuery{Tokens: []cqlToken{{Lemma: "kupé", Sublemma: "kupé", Pos: "NAF", Word: "kupé"}}}},
		{Rule: "Noun__Gender", Query: cqlQuery{Tokens: []cqlToken{{Lemma: "kupé", Sublemma: "kupé", Pos: "NAF", Word: "kupé", Gender: "N"}}}},
	}, trace.Rules)
	assert.Equal(t, trace.Rules[2].Query, query)
}

func TestCreateCQLTrace(t *testing.T) {
	actions := &Actions{cqlCorpusAliases: map[string]string{"basicCopy": "basic"}}
	query := cqlQuery{Tokens: []cqlToken{{Lemma: "čůrák", Sublemma: "čůrák", Pos: "N", Gender: "I"}}}
	trace := CQLTrace{Query: query.clone()}
	actions.createCQL(
		[]corpusFeatures{basicCorpus, lemmaCorpus, tagsetCorpus},
		query,
		map[string]dictMatch{
			"basic": {Level: dictLevelPos, Entries: []dictionary.Lemma{{Lemma: "čurák", Sublemmas: []dictionary.Sublemma{{Value: "čůrák"}}, PoS: "N", TagKey: "N-M------------"}}},
			"lemma": {Blocked: true},
		},
		&trace,
	)
	assert.Equal(t, map[string]CQLCorpusTrace{
		"basic": {
			DictLevel:   "pos",
			DictEntries: []string{"čurák/čůrák/N/N-M------------"},
			Rules: []CQLTraceStep{{
				Rule:  "Dict__Restrict",
				Query: cqlQuery{Tokens: []cqlToken{{Lemma: "čurák", Sublemma: "čůrák", Pos: "N"}}},
			}},
		},
		"lemma":     {DictLevel: "notFound", DictEntries: []string{}, RelaxationBlocked: true},
		"tagset":    {DictLevel: "notSearched"},
		"basicCopy": {AliasOf: "basic"},
	}, trace.Corpora)
}
