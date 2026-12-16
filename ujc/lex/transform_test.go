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
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSortVariantsMixedSources(t *testing.T) {
	variants := []LexItem{
		{Key: LexKey{Lemma: "smát si", Pos: PosVerb}, VariantSource: SourceIJP},
		{Key: LexKey{Lemma: "smát se", Pos: PosVerb}, VariantSource: SourceASSC, Sources: map[Source][]LexID{
			SourceASSC: {{ID: "1", GroupOrder: 1}},
		}},
	}
	// variant without data of its source must not panic
	sorted := sortVariants(variants)
	assert.Equal(t, "smát si", sorted[0].Key.Lemma)
	assert.Equal(t, "smát se", sorted[1].Key.Lemma)
}

func TestSortVariantsDeferredLast(t *testing.T) {
	variants := []LexItem{
		{Key: LexKey{Lemma: "transfusní", Pos: PosAdj}, VariantSource: "test", IsDeferred: true},
		{Key: LexKey{Lemma: "transfuzní", Pos: PosAdj}, VariantSource: SourceIJP},
		{Key: LexKey{Lemma: "transfúzní", Pos: PosAdj}, VariantSource: SourceIJP},
	}
	sorted := sortVariants(variants)
	assert.Equal(t, "transfuzní", sorted[0].Key.Lemma)
	assert.Equal(t, "transfúzní", sorted[1].Key.Lemma)
	assert.Equal(t, "transfusní", sorted[2].Key.Lemma)
}

func TestResolveGroups(t *testing.T) {
	assc := map[Source][]LexID{SourceASSC: {{ID: "1"}}}
	ijp := map[Source][]LexID{SourceIJP: {{ID: "2"}}}
	variants := []LexItem{
		{Key: LexKey{Lemma: "čurák", Pos: PosNoun, Gender: GenderMascInan}, Sources: assc},
		{Key: LexKey{Lemma: "čurák", Pos: PosNoun, Gender: GenderMascAnim}, Sources: assc},
		// the same PoS and gender, regardless of the source
		{Key: LexKey{Lemma: "čůrák", Pos: PosNoun, Gender: GenderMascInan}, Sources: ijp},
		// reflexive particle does not distinguish the groups
		{Key: LexKey{Lemma: "smát se", Pos: PosVerb, Aspect: AspectImp}, Sources: assc},
		{Key: LexKey{Lemma: "smát si", Pos: PosVerb, Aspect: AspectImp}, Sources: ijp},
		{Key: LexKey{Lemma: "smát", Pos: PosVerb, Aspect: AspectImp}, Sources: ijp},
		// DTIJCR parts are not distinguished
		{Key: LexKey{Lemma: "ale", Pos: PosDTIJCR}, Sources: assc},
		{Key: LexKey{Lemma: "ále", Pos: PosInter}, Sources: assc},
		// variants sharing source items are not joined if they differ in PoS
		{Key: LexKey{Lemma: "devatero", Pos: PosNum}, Sources: ijp},
		// corpus data are not lexicon data
		{Key: LexKey{Lemma: "čurák", Pos: PosNoun, Gender: GenderMascInan}, Sources: map[Source][]LexID{SourceCorpus: {{}}}},
		{Key: LexKey{Lemma: "smích", Pos: PosNoun, Gender: GenderMascInan}},
		// deferred variants have their own group, regardless of their PoS
		{Key: LexKey{Lemma: "čůrák", Pos: PosNoun, Gender: GenderMascInan}, Sources: ijp, IsDeferred: true},
	}
	result, err := ResolveGroups(context.Background(), TransformEnv{}, variants)
	assert.NoError(t, err)
	groups := make([]int, len(result))
	for i, v := range result {
		groups[i] = v.Group
	}
	assert.Equal(t, []int{1, 2, 1, 3, 3, 3, 4, 4, 5, 0, 0, deferredGroup}, groups)
}

func TestIJPRemoveUninflectedPerItem(t *testing.T) {
	variants := []LexItem{
		{Key: LexKey{Lemma: "fajn", Pos: PosAdj, Uninflected: UninflectedTrue}, VariantSource: SourceASSC, Sources: map[Source][]LexID{
			SourceASSC: {{ID: "1"}}, SourceIJP: {{ID: "2"}},
		}},
		{Key: LexKey{Lemma: "fajn", Pos: PosAdj, Uninflected: UninflectedTrue}, VariantSource: SourceIJP, Sources: map[Source][]LexID{
			SourceIJP: {{ID: "2"}},
		}},
		{Key: LexKey{Lemma: "fajn", Pos: PosAdj, Uninflected: UninflectedFalse}, VariantSource: SourceASSC},
	}
	result, err := IJP__RemoveUninflected(context.Background(), TransformEnv{}, variants)
	assert.NoError(t, err)
	assert.False(t, result[0].HasSource(SourceIJP))
	// items of IJP keep their source data
	assert.True(t, result[1].HasSource(SourceIJP))
}

func TestIJPCompatiblePos(t *testing.T) {
	// CPN and CPA groups
	assert.Equal(t, []string{PosPron, PosNoun, PosAdj}, ijpCompatiblePos(PosNum))
	assert.Equal(t, []string{PosNum, PosNoun, PosAdj}, ijpCompatiblePos(PosPron))
	// N and A are not joined with each other
	assert.Equal(t, []string{PosNum, PosPron}, ijpCompatiblePos(PosNoun))
	assert.Equal(t, []string{PosNum, PosPron}, ijpCompatiblePos(PosAdj))
	assert.Empty(t, ijpCompatiblePos(PosVerb))
	assert.Empty(t, ijpCompatiblePos(PosDTIJCR))
}

func TestAppendLexIDs(t *testing.T) {
	ids := appendLexIDs(nil, LexID{ID: "1"}, LexID{ID: "2"})
	// ids found under more PoS are not duplicated and earlier ids are kept
	ids = appendLexIDs(ids, LexID{ID: "2"}, LexID{ID: "3"})
	assert.Equal(t, []LexID{{ID: "1"}, {ID: "2"}, {ID: "3"}}, ids)
}

func TestHasOtherSource(t *testing.T) {
	assert.False(t, hasOtherSource(map[Source][]LexID{SourceIJP: {{ID: "1"}}}, SourceIJP))
	assert.False(t, hasOtherSource(map[Source][]LexID{SourceIJP: {{ID: "1"}}, SourceASSC: {}}, SourceIJP))
	assert.True(t, hasOtherSource(map[Source][]LexID{SourceIJP: {{ID: "1"}}, SourceASSC: {{ID: "2"}}}, SourceIJP))
}
