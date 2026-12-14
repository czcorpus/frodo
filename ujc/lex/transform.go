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
	"database/sql"
	"fmt"
	"slices"

	"github.com/czcorpus/cnc-gokit/collections"
	"github.com/rs/zerolog/log"
)

// TransformEnv holds data shared by all transformations of one search
type TransformEnv struct {
	DB             *sql.DB
	SourcePriority []Source
}

type LexTransform func(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error)

// transformations applied before source data are joined to the variants
var preSourceTransforms = []LexTransform{
	DTIJCR__MergeItems,
}

// transformations applied after source data are joined to the variants
var postSourceTransforms = []LexTransform{
	DTIJCR__ResolvePos,
	IJP__C_Is_NAP,
	IJP__RemoveUninflected,
	IJP__ResolveVariantKey,
	SortVariants,
	ResolveGroups,
}

func samePos(sources []LexID) bool {
	for _, item := range sources {
		if item.Key.Pos != sources[0].Key.Pos {
			return false
		}
	}
	return true
}

func samePlurality(sources []LexID) bool {
	for _, item := range sources {
		if item.Key.Plurality != sources[0].Key.Plurality {
			return false
		}
	}
	return true
}

// sourcePriorityIndex returns the priority index of the source,
// sources missing in the priority list come last
func sourcePriorityIndex(sourcePriority []Source, src Source) int {
	if i := slices.Index(sourcePriority, src); i >= 0 {
		return i
	}
	return len(sourcePriority)
}

func sourceHasHigherPriority(sourcePriority []Source, src, other Source) bool {
	if src == other {
		return false
	}
	for _, v := range sourcePriority {
		if v == src {
			return true
		}
		if v == other {
			return false
		}
	}
	return false
}

func ApplyTransformations(ctx context.Context, env TransformEnv, variants []LexItem, transforms ...LexTransform) ([]LexItem, error) {
	var err error
	for _, transform := range transforms {
		if transform == nil {
			continue
		}
		variants, err = transform(ctx, env, variants)
		if err != nil {
			return nil, fmt.Errorf("failed to transform data: %w", err)
		}
	}
	return variants, nil
}

// SortVariants sorts variants by data of their variant sources
func SortVariants(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	return sortVariants(variants), nil
}

// ResolveGroups assigns groups to variants, variants with the same PoS (see groupPos),
// gender and aspect belong to the same group regardless of their source and reflexive
// particle (e.g. "čurák" and "čůrák", "bloknout" and "bloknout se"). Groups are numbered
// by the order of their first variant. Deferred variants have their own group
// (see deferredGroup), variants without lexicon source data are left without group (0).
func ResolveGroups(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	type groupKey struct{ pos, gender, aspect string }
	groupIDs := make(map[groupKey]int)
	for i, variant := range variants {
		if variant.IsDeferred {
			variants[i].Group = deferredGroup
			continue
		}
		if !hasLexiconSource(variant) {
			variants[i].Group = 0
			continue
		}
		key := groupKey{groupPos(variant.Key.Pos), variant.Key.Gender, variant.Key.Aspect}
		if _, ok := groupIDs[key]; !ok {
			groupIDs[key] = len(groupIDs) + 1
		}
		variants[i].Group = groupIDs[key]
	}
	return variants, nil
}

// groupPos returns PoS used for grouping, DTIJCR parts (except C) are not distinguished,
// as their items are merged (see DTIJCR__MergeItems) and resolved back (see DTIJCR__ResolvePos)
func groupPos(pos string) string {
	switch pos {
	case PosDTIJCR, PosDTIJ, PosAdv, PosPart, PosInter, PosConj, PosPrep:
		return PosDTIJCR
	}
	return pos
}

// hasLexiconSource tests whether the variant has data of any lexicon (non-corpus) source
func hasLexiconSource(variant LexItem) bool {
	for source, ids := range variant.Sources {
		if source != SourceCorpus && len(ids) > 0 {
			return true
		}
	}
	return false
}

func DTIJCR__MergeItems(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	// making DTIJCR group from any DTIJ, D, T, I, J, R item
	var result []LexItem
	for _, item := range variants {
		if item.Key.Pos != PosNum {
			if item.Key.Pos == PosDTIJ ||
				item.Key.Pos == PosAdv ||
				item.Key.Pos == PosPart ||
				item.Key.Pos == PosInter ||
				item.Key.Pos == PosConj ||
				item.Key.Pos == PosPrep {
				item.Key.Pos = PosDTIJCR
			}
			if collections.SliceFindIndex(result, func(v LexItem) bool { return item.Key == v.Key }) == -1 {
				result = append(result, item)
			}
		}
	}
	// join C item to DTIJCR group, if some exists
	for _, item := range variants {
		if item.Key.Pos == PosNum {
			item.Key.Pos = PosDTIJCR
			if collections.SliceFindIndex(result, func(v LexItem) bool { return item.Key == v.Key }) == -1 {
				item.Key.Pos = PosNum
				result = append(result, item)
			}
		}
	}

	return result, nil
}

func DTIJCR__ResolvePos(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	// reduce DTIJCR to only one value, if possible
	for i, item := range variants {
		if item.Key.Pos == PosDTIJCR {
			for _, source := range env.SourcePriority {
				if v, ok := item.Sources[source]; ok {
					variants[i].PosSource = source
					if samePos(v) {
						variants[i].Key.Pos = v[0].Key.Pos
					}
					break
				}
			}
		}
	}
	return variants, nil
}

// IJP__C_Is_NAP joins C and N|A|P items of IJP and other sources,
// the variant source of each item decides the direction
func IJP__C_Is_NAP(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	for i, item := range variants {
		// if IJP is higher than used source, there should be no ijp data
		if sourceHasHigherPriority(env.SourcePriority, SourceIJP, item.VariantSource) {
			continue

		} else if item.VariantSource == SourceIJP {
			// join C from other sources to NAP in IJP
			if item.PosSource == SourceIJP && (item.Key.Pos == PosNoun || item.Key.Pos == PosAdj || item.Key.Pos == PosPron) && len(item.Sources) == 1 {
				search := LexKey{
					Lemma:       item.Key.Lemma,
					Pos:         PosNum,
					Gender:      GenderUnknown,
					Aspect:      AspectUnknown,
					Uninflected: UninflectedFalse,
					Plurality:   PluralityUnknown,
				}
				sources, err := SearchSources(ctx, env.DB, search)
				if err != nil {
					return nil, fmt.Errorf("failed to search C for N|A|P in IJP: %w", err)
				}
				if len(sources) > 0 {
					sources[SourceIJP] = item.Sources[SourceIJP]
					variants[i].Sources = sources
				}
			}

		} else {
			// join NAP from IJP to C in used source
			if !item.HasSource(SourceIJP) && item.Key.Pos == PosNum && item.Key.Uninflected == UninflectedFalse {
				for _, pos := range []string{PosNoun, PosAdj, PosPron} {
					search := LexKey{
						Lemma:       item.Key.Lemma,
						Pos:         pos,
						Gender:      GenderUnknown,
						Aspect:      AspectUnknown,
						Uninflected: UninflectedFalse,
						Plurality:   PluralityUnknown,
					}
					ids, err := SearchLexItemID(ctx, env.DB, search, SourceIJP)
					if err != nil {
						return nil, fmt.Errorf("failed to join N|A|P to C in IJP: %w", err)
					}
					if len(ids) != 0 {
						variants[i].Sources[SourceIJP] = ids
					}
				}
			}
		}
	}
	return variants, nil
}

func IJP__ResolveVariantKey(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	// IJP should never be source of PoS/plurality
	// select highest available source from env.SourcePriority list
	for i, item := range variants {
		if item.PosSource == SourceIJP {
			for _, source := range env.SourcePriority {
				if v, ok := item.Sources[source]; source != SourceIJP && ok && samePos(v) {
					item.PosSource = source
					item.Key.Pos = v[0].Key.Pos
					if samePlurality(v) {
						item.Key.Plurality = v[0].Key.Plurality
					} else {
						log.Debug().Any("key", item.Key).Msgf("found multiple plurality items, can not resolve")
					}
					break
				}
			}
			if item.PosSource == SourceIJP {
				item.PosSource = SourceEmpty
			}
			variants[i] = item
		}
	}
	return variants, nil
}

func IJP__RemoveUninflected(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	// remove ijp source from uninflected data if inflected variant exists
	for i, item := range variants {
		if item.VariantSource != SourceIJP && item.Key.Uninflected == UninflectedTrue && item.HasSource(SourceIJP) {
			search := item.Key
			search.Uninflected = UninflectedFalse
			if hasVariant(search, variants) {
				delete(variants[i].Sources, SourceIJP)
			}
		}
	}
	return variants, nil
}
