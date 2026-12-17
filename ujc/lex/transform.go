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
	IJP__CompatiblePos,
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

// ijpCompatiblePosGroups lists groups of PoS which are not reliably distinguished
// in IJP, any two PoS of the same group can be joined (see IJP__CompatiblePos),
// e.g. "tisíc" (C in ASSČ, N in IJP), "jeden" (C/P) or "bůhvíjaký" (A/P).
// N and A are not joined with each other.
var ijpCompatiblePosGroups = [][]string{
	{PosNum, PosPron, PosNoun}, // CPN
	{PosNum, PosPron, PosAdj},  // CPA
}

// ijpCompatiblePos returns PoS which can be joined with the given PoS
// (see ijpCompatiblePosGroups), the order follows the groups definition
func ijpCompatiblePos(pos string) []string {
	var result []string
	for _, group := range ijpCompatiblePosGroups {
		if !slices.Contains(group, pos) {
			continue
		}
		for _, p := range group {
			if p != pos && !slices.Contains(result, p) {
				result = append(result, p)
			}
		}
	}
	return result
}

// appendLexIDs appends ids not yet contained in the list (compared by ID)
func appendLexIDs(ids []LexID, newIDs ...LexID) []LexID {
	for _, id := range newIDs {
		if !slices.ContainsFunc(ids, func(v LexID) bool { return v.ID == id.ID }) {
			ids = append(ids, id)
		}
	}
	return ids
}

// hasOtherSource tests whether sources contain data of any source except the given one
func hasOtherSource(sources map[Source][]LexID, source Source) bool {
	for src, ids := range sources {
		if src != source && len(ids) > 0 {
			return true
		}
	}
	return false
}

// IJP__CompatiblePos joins items of IJP and other sources with PoS of the same
// compatible group (see ijpCompatiblePosGroups), the variant source of each
// item decides the direction
func IJP__CompatiblePos(ctx context.Context, env TransformEnv, variants []LexItem) ([]LexItem, error) {
	for i, item := range variants {
		compatiblePos := ijpCompatiblePos(item.Key.Pos)
		if len(compatiblePos) == 0 {
			continue
		}

		// if IJP is higher than used source, there should be no ijp data
		if sourceHasHigherPriority(env.SourcePriority, SourceIJP, item.VariantSource) {
			continue

		} else if item.VariantSource == SourceIJP {
			// join other sources to the IJP item, the first compatible PoS found
			// in other sources is used, so the PoS can be resolved later
			// (see IJP__ResolveVariantKey)
			if item.PosSource != SourceIJP || len(item.Sources) != 1 {
				continue
			}
			for _, pos := range compatiblePos {
				search := LexKey{
					Lemma:       item.Key.Lemma,
					Pos:         pos,
					Gender:      GenderUnknown,
					Aspect:      AspectUnknown,
					Uninflected: UninflectedFalse,
					Plurality:   PluralityUnknown,
				}
				sources, err := SearchSources(ctx, env.DB, search)
				if err != nil {
					return nil, fmt.Errorf("failed to search %s for %s in IJP: %w", pos, item.Key.Pos, err)
				}
				if hasOtherSource(sources, SourceIJP) {
					sources[SourceIJP] = item.Sources[SourceIJP]
					variants[i].Sources = sources
					break
				}
			}

		} else {
			// join IJP items of all compatible PoS to the item of used source
			if item.HasSource(SourceIJP) || item.Key.Uninflected != UninflectedFalse {
				continue
			}
			var ijpIDs []LexID
			for _, pos := range compatiblePos {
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
					return nil, fmt.Errorf("failed to join %s in IJP to %s: %w", pos, item.Key.Pos, err)
				}
				ijpIDs = appendLexIDs(ijpIDs, ids...)
			}
			if len(ijpIDs) > 0 {
				if variants[i].Sources == nil {
					variants[i].Sources = make(map[Source][]LexID)
				}
				variants[i].Sources[SourceIJP] = ijpIDs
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
