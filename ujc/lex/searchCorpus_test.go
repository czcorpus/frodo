// Copyright 2026 Martin Zimandl <martin.zimandl@gmail.com>
// Copyright 2026 Institute of the Czech National Corpus,
//                Faculty of Arts, Charles University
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
	"regexp"
	"strings"
	"testing"

	"github.com/czcorpus/cnc-gokit/util"
	"github.com/stretchr/testify/assert"
)

func TestTagKeySpecifier(t *testing.T) {
	assert.Equal(t, "F", tagKeyToSpecifier(dictionary.Lemma{PoS: "N", TagKey: "N-F------------"}))
	assert.Equal(t, "Y", tagKeyToSpecifier(dictionary.Lemma{PoS: "N", TagKey: "N-Y------------"}))
	assert.Equal(t, "P", tagKeyToSpecifier(dictionary.Lemma{PoS: "V", TagKey: "V-----------P--"}))
	assert.Equal(t, "", tagKeyToSpecifier(dictionary.Lemma{PoS: "N", TagKey: "N--------------"}))
	assert.Equal(t, "", tagKeyToSpecifier(dictionary.Lemma{PoS: "N", TagKey: "N"}))
	assert.Equal(t, "", tagKeyToSpecifier(dictionary.Lemma{PoS: "A", TagKey: "A-F------------"}))
}

func TestSetTagKeySpecifier(t *testing.T) {
	entry := dictionary.Lemma{PoS: "N"}
	setTagKeySpecifier(&entry, "F")
	assert.Equal(t, "N-F------------", entry.TagKey)
	setTagKeySpecifier(&entry, "")
	assert.Equal(t, "N--------------", entry.TagKey)

	entry = dictionary.Lemma{PoS: "V", TagKey: "V---------N----"}
	setTagKeySpecifier(&entry, "P")
	assert.Equal(t, "V---------N-P--", entry.TagKey)

	entry = dictionary.Lemma{PoS: "A", TagKey: "A"}
	setTagKeySpecifier(&entry, "F")
	assert.Equal(t, "A", entry.TagKey)
}

func TestSpecifiersMatch(t *testing.T) {
	assert.True(t, specifiersMatch("", "F"))
	assert.True(t, specifiersMatch("F", "F"))
	assert.True(t, specifiersMatch("Y", "I"))
	assert.True(t, specifiersMatch("M", "Y"))
	assert.False(t, specifiersMatch("F", "M"))
	assert.False(t, specifiersMatch("Y", "F"))
}

func TestMergeSpecifiers(t *testing.T) {
	assert.Equal(t, "F", mergeSpecifiers("F", "F"))
	assert.Equal(t, "Y", mergeSpecifiers("M", "I"))
	assert.Equal(t, "Y", mergeSpecifiers("Y", "I"))
	assert.Equal(t, "", mergeSpecifiers("M", "F"))
	assert.Equal(t, "", mergeSpecifiers("P", "I"))
	assert.Equal(t, "", mergeSpecifiers("", "M"))
}

func TestCorpusLexKey(t *testing.T) {
	assert.Equal(t, LexKey{Lemma: "pes", Pos: "N", Gender: "M"}, corpusLexKey("pes", dictionary.Lemma{PoS: "N", TagKey: "N-M------------"}))
	assert.Equal(t, LexKey{Lemma: "pes", Pos: "N", Gender: GenderMascAnimInan}, corpusLexKey("pes", dictionary.Lemma{PoS: "N", TagKey: "N-Y------------"}))
	assert.Equal(t, LexKey{Lemma: "dělat", Pos: "V", Aspect: "I"}, corpusLexKey("dělat", dictionary.Lemma{PoS: "V", TagKey: "V-----------I--"}))
}

func TestAttachCorpusSource(t *testing.T) {
	item := LexItem{Sources: map[Source][]LexID{}}
	sublemmas := []dictionary.Sublemma{{Value: "žluto"}}
	found := []dictionary.Lemma{
		{Lemma: "žluto", PoS: "D", TagKey: "D--------------", Sublemmas: sublemmas},
		{Lemma: "žluto", PoS: "N", TagKey: "N-N------------", Sublemmas: sublemmas},
		{Lemma: "žluto", PoS: "D", TagKey: "D-------1------", Sublemmas: sublemmas},
	}
	entry := mergeCorpusEntries("žluto", "", found)
	attachCorpusSource(&item, entry, found)
	assert.Equal(t, []LexID{
		{Key: LexKey{Lemma: "žluto", Pos: "D"}},
		{Key: LexKey{Lemma: "žluto", Pos: "N", Gender: "N"}},
	}, item.Sources[SourceCorpus])

	// entries without specifier use the specifier of the merged entry
	item = LexItem{Sources: map[Source][]LexID{}}
	found = []dictionary.Lemma{{Lemma: "pes", PoS: "N", TagKey: "N--------------", Sublemmas: []dictionary.Sublemma{{Value: "pes"}}}}
	entry = mergeCorpusEntries("pes", "N", found)
	setTagKeySpecifier(entry, "M")
	attachCorpusSource(&item, entry, found)
	assert.Equal(t, []LexID{{Key: LexKey{Lemma: "pes", Pos: "N", Gender: "M"}}}, item.Sources[SourceCorpus])

	// merged entry is used without found entries (multi-word terms)
	item = LexItem{Sources: map[Source][]LexID{}}
	entry = &dictionary.Lemma{PoS: "A N", Sublemmas: []dictionary.Sublemma{{Value: "modrá velryba"}}}
	attachCorpusSource(&item, entry, nil)
	assert.Equal(t, []LexID{{Key: LexKey{Lemma: "modrá velryba", Pos: "A N"}}}, item.Sources[SourceCorpus])
}

func TestMergeTagKeyVariants(t *testing.T) {
	ans := mergeTagKeyVariants([]dictionary.Lemma{
		{
			Lemma: "pes", PoS: "N", TagKey: "N-M------------",
			Forms:     []dictionary.Form{{Value: "pes", Sublemma: "pes", Count: 10}},
			Sublemmas: []dictionary.Sublemma{{Value: "pes", Count: 10}},
			Count:     10, SimFreqScore: 5,
		},
		{Lemma: "pes", PoS: "A", TagKey: "A--------------", Count: 1},
		{
			Lemma: "pes", PoS: "N", TagKey: "N-I------------",
			Forms: []dictionary.Form{
				{Value: "pes", Sublemma: "pes", Count: 2},
				{Value: "psy", Sublemma: "pes", Count: 1},
			},
			Sublemmas: []dictionary.Sublemma{{Value: "pes", Count: 3}},
			Count:     3, SimFreqScore: 1,
		},
	})
	assert.Len(t, ans, 2)
	assert.Equal(t, "N-Y------------", ans[0].TagKey)
	assert.Equal(t, 13, ans[0].Count)
	assert.InDelta(t, 6.0, ans[0].SimFreqScore, 0.001)
	assert.ElementsMatch(t, []dictionary.Form{
		{Value: "pes", Sublemma: "pes", Count: 12},
		{Value: "psy", Sublemma: "pes", Count: 1},
	}, ans[0].Forms)
	assert.Equal(t, []dictionary.Sublemma{{Value: "pes", Count: 13}}, ans[0].Sublemmas)
	assert.Equal(t, "A", ans[1].PoS)
}

func TestCreateTagKeyPattern(t *testing.T) {
	assert.Equal(t, "^[N].F............", createTagKeyPattern(cqlToken{Pos: "N", Gender: "F"}))
	assert.Equal(t, "^[N].[MI]............", createTagKeyPattern(cqlToken{Pos: "N", Gender: tagGenderMasc}))
	assert.Equal(t, "^[NAF]..............", createTagKeyPattern(cqlToken{Pos: "NAF"}))
	assert.Equal(t, "^[V]...........P..", createTagKeyPattern(cqlToken{Pos: "V", Aspect: "P"}))
	assert.Equal(t, "^[V]..............", createTagKeyPattern(cqlToken{Pos: "V", Aspect: AspectBoth}))
	assert.Equal(t, "", createTagKeyPattern(cqlToken{Lemma: "pes"}))
}

// fakeDictSearch searches entries (with a single sublemma) like the corpus dictionary
func fakeDictSearch(entries ...dictionary.Lemma) dictSearch {
	return func(token cqlToken, level dictLevel) ([]dictionary.Lemma, error) {
		tagKeyPattern := regexp.MustCompile(util.Ternary(level == dictLevelTags, createTagKeyPattern(token), ""))
		var ans []dictionary.Lemma
		for _, entry := range entries {
			if entry.Sublemmas[0].Value != token.Sublemma ||
				level != dictLevelAny && token.Pos != "" && !strings.Contains(token.Pos, entry.PoS) ||
				!tagKeyPattern.MatchString(entry.TagKey) {
				continue
			}
			ans = append(ans, entry)
		}
		return ans, nil
	}
}

func dictEntry(lemma, tagKey string) dictionary.Lemma {
	return dictionary.Lemma{Lemma: lemma, PoS: tagKey[:1], TagKey: tagKey, Sublemmas: []dictionary.Sublemma{{Value: lemma}}}
}

func singleTokenQuery(token cqlToken) cqlQuery {
	return cqlQuery{Tokens: []cqlToken{token}}
}

func TestFindDictMatchesRelaxGender(t *testing.T) {
	lurdyI := dictEntry("Lurdy", "N-I------------")
	matches, err := findDictMatches(
		[]cqlQuery{singleTokenQuery(cqlToken{Sublemma: "Lurdy", Pos: "N", Gender: "F"})},
		fakeDictSearch(lurdyI),
	)
	assert.NoError(t, err)
	assert.Equal(t, []dictMatch{{Level: dictLevelPos, Entries: []dictionary.Lemma{lurdyI}}}, matches)
}

func TestFindDictMatchesRelaxPos(t *testing.T) {
	mismasN := dictEntry("mišmaš", "N-I------------")
	matches, err := findDictMatches(
		[]cqlQuery{singleTokenQuery(cqlToken{Sublemma: "mišmaš", Pos: "A"})},
		fakeDictSearch(mismasN),
	)
	assert.NoError(t, err)
	assert.Equal(t, []dictMatch{{Level: dictLevelAny, Entries: []dictionary.Lemma{mismasN}}}, matches)
}

func TestFindDictMatchesStrictSibling(t *testing.T) {
	lurdyI := dictEntry("Lurdy", "N-I------------")
	matches, err := findDictMatches(
		[]cqlQuery{
			singleTokenQuery(cqlToken{Sublemma: "Lurdy", Pos: "N", Gender: "F"}),
			singleTokenQuery(cqlToken{Sublemma: "Lurdy", Pos: "N", Gender: "I"}),
		},
		fakeDictSearch(lurdyI),
	)
	assert.NoError(t, err)
	assert.Equal(t, []dictMatch{{Blocked: true}, {Level: dictLevelTags, Entries: []dictionary.Lemma{lurdyI}}}, matches)
}

func TestFindDictMatchesSharedRelaxed(t *testing.T) {
	lurdyI := dictEntry("Lurdy", "N-I------------")
	matches, err := findDictMatches(
		[]cqlQuery{
			singleTokenQuery(cqlToken{Sublemma: "Lurdy", Pos: "N", Gender: "F"}),
			singleTokenQuery(cqlToken{Sublemma: "Lurdy", Pos: "N", Gender: "N"}),
		},
		fakeDictSearch(lurdyI),
	)
	assert.NoError(t, err)
	relaxed := dictMatch{Level: dictLevelPos, Entries: []dictionary.Lemma{lurdyI}}
	assert.Equal(t, []dictMatch{relaxed, relaxed}, matches)
}

func TestFindDictMatchesSkipped(t *testing.T) {
	matches, err := findDictMatches(
		[]cqlQuery{
			singleTokenQuery(cqlToken{Sublemma: "covid", Pos: "N", Gender: "I"}),
			{Tokens: []cqlToken{{Sublemma: "po"}, {Sublemma: "anglicku"}}},
		},
		fakeDictSearch(dictEntry("pes", "N-M------------")),
	)
	assert.NoError(t, err)
	assert.Equal(t, []dictMatch{{}, {}}, matches)
}

func TestFilterDerivedEntries(t *testing.T) {
	ans := filterDerivedEntries([]dictionary.Lemma{
		{Lemma: "vědomý", PoS: "A", TagKey: "A---------A----", Sublemmas: []dictionary.Sublemma{{Value: "vědomý"}}},
		{Lemma: "vědomý", PoS: "A", TagKey: "A---------N----", Sublemmas: []dictionary.Sublemma{{Value: "vědomý"}}},
		{Lemma: "vědomý", PoS: "A", TagKey: "A---------A----", Sublemmas: []dictionary.Sublemma{{Value: "sebevědomý"}}},
		{Lemma: "sebevrah", PoS: "N", TagKey: "N-M------------", Sublemmas: []dictionary.Sublemma{{Value: "sebevrah"}}},
		{Lemma: "dělat", PoS: "V", Sublemmas: []dictionary.Sublemma{{Value: "dělat"}}},
	})
	assert.Len(t, ans, 3)
	assert.Equal(t, "A---------A----", ans[0].TagKey)
	assert.Equal(t, "vědomý", ans[0].Sublemmas[0].Value)
	assert.Equal(t, "sebevrah", ans[1].Lemma)
	assert.Equal(t, "dělat", ans[2].Lemma)
}
