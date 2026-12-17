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
	"frodo/dictionary"
	"slices"
	"strings"

	"github.com/czcorpus/cnc-gokit/collections"
)

// search runs the whole lexicon search pipeline:
//  1. find lexicon candidates for the term (and its "se"/"si" variants) + typo suggestions
//  2. resolve lex items (variants) of the main candidate and its proxy lemmas, including their source data
//  3. join each lex item with corpus data
//  4. append corpus-only sublemma variants explicitly searched by the user
//
// If no lexicon candidate is found, only corpus entries matching the term are returned.
func (actions *Actions) search(ctx context.Context, corpusId, searchTerm string) (LexDictResponse, error) {
	if err := ValidateCorpusName(corpusId); err != nil {
		return LexDictResponse{}, err
	}

	candidates, typoSuggestions, err := actions.findCandidates(ctx, corpusId, searchTerm)
	if err != nil {
		return LexDictResponse{}, err
	}
	if len(candidates) == 0 {
		// term is not in lexicon, return just corpus entries
		corpus, err := actions.loadCorpusRef(ctx, corpusId)
		if err != nil {
			return LexDictResponse{}, err
		}
		matches, err := actions.searchCorpusOnlyEntries(ctx, corpus, searchTerm)
		if err != nil {
			return LexDictResponse{}, err
		}
		return LexDictResponse{Matches: matches, Suggestions: typoSuggestions}, nil
	}

	// first candidate will be used for search, the rest will be used as suggestions
	usedCandidate := candidates[0]
	suggestions := append(collections.SliceMap(candidates[1:], func(item LemmatizedTerm, i int) string {
		return item.Term
	}), typoSuggestions...)

	lexItems, err := actions.resolveLexItems(ctx, usedCandidate)
	if err != nil {
		return LexDictResponse{}, err
	}
	// just in case..., should not happen, since searched item is certainly in dictionary, `variantSource` exists
	// TODO? corpus source
	if len(lexItems) == 0 {
		return LexDictResponse{Matches: []dictionary.Lemma{}, Suggestions: suggestions}, nil
	}

	corpus, err := actions.loadCorpusRef(ctx, corpusId)
	if err != nil {
		return LexDictResponse{}, err
	}

	variants, err := actions.matchCorpusEntries(ctx, corpus, searchTerm, usedCandidate, lexItems)
	if err != nil {
		return LexDictResponse{}, err
	}

	variants, err = actions.addCorpusSublemmaVariants(ctx, corpus, searchTerm, variants)
	if err != nil {
		return LexDictResponse{}, err
	}

	// remove found variants and duplicates from suggestions
	seen := make(map[string]struct{}, len(lexItems)+len(suggestions))
	for _, item := range lexItems {
		seen[item.Key.Lemma] = struct{}{}
	}
	suggestions = collections.SliceFilter(suggestions, func(v string, i int) bool {
		if _, found := seen[v]; found {
			return false
		}
		seen[v] = struct{}{}
		return true
	})

	return LexDictResponse{Matches: variants, Suggestions: suggestions}, nil
}

// reflexive particles stripped from the end of the searched term
var reflexiveParticles = []string{"si", "sis", "se", "ses"}

// splitReflexive splits the multi-word term into its base and trailing
// reflexive particle, the particle is empty if the term has none
func splitReflexive(term string) (string, string) {
	parts := strings.Fields(term)
	if len(parts) > 1 {
		lastPart := parts[len(parts)-1]
		if collections.SliceContains(reflexiveParticles, lastPart) {
			return strings.Join(parts[:len(parts)-1], " "), lastPart
		}
	}
	return term, ""
}

// generatePossibleSearchTerms returns the term without reflexive particle
// followed by its "se" and "si" variants
func generatePossibleSearchTerms(searchTerm string) []string {
	baseTerm, _ := splitReflexive(searchTerm)
	return []string{
		baseTerm,
		baseTerm + " se",
		baseTerm + " si",
	}
}

// searchedLexTerm returns the lex term the user searched for, i.e. the candidate term
// with the reflexive particle of the searched term. The candidate may be found
// by another variant of the searched term (e.g. "smát" for "smát se").
func searchedLexTerm(candidateTerm, searchTerm string) string {
	candidateBase, _ := splitReflexive(candidateTerm)
	_, particle := splitReflexive(searchTerm)
	if particle == "" {
		return candidateBase
	}
	return candidateBase + " " + particle
}

// findCandidates tries the term and its "se"/"si" variants and returns lexicon candidates
// of the first variant with any match, together with typo suggestions of all tried variants.
func (actions *Actions) findCandidates(ctx context.Context, corpusId, searchTerm string) ([]LemmatizedTerm, []string, error) {
	typoSuggestions := make([]string, 0, 10)
	for _, searchTermVariant := range generatePossibleSearchTerms(searchTerm) {
		values, err := SearchTypoSuggestions(ctx, actions.db.DB(), searchTermVariant)
		if err != nil {
			return nil, nil, err
		}
		for _, v := range values {
			if !collections.SliceContains(typoSuggestions, v) {
				typoSuggestions = append(typoSuggestions, v)
			}
		}

		candidates, err := actions.getSearchCandidates(ctx, corpusId, searchTermVariant)
		if err != nil {
			return nil, nil, err
		}
		if len(candidates) > 0 {
			return candidates, typoSuggestions, nil
		}
	}
	return nil, typoSuggestions, nil
}

// searchTermVariants finds lexicon variants of the candidate and its "se"/"si" terms.
// Each term is searched in its own main source, so the variants do not depend
// on which term the candidate was found by. If the candidate has no source,
// its main source is used as well.
func (actions *Actions) searchTermVariants(ctx context.Context, candidate LemmatizedTerm) ([]LexItem, error) {
	var lexItems []LexItem
	for _, searchTermVariant := range generatePossibleSearchTerms(candidate.Term) {
		searchCandidate := candidate
		searchCandidate.Term = searchTermVariant
		if searchTermVariant != candidate.Term || searchCandidate.Source == "" {
			source, err := actions.findMainSource(ctx, searchTermVariant)
			if err != nil {
				return nil, err
			}
			if source == "" {
				continue
			}
			searchCandidate.Source = source
		}
		data, err := SearchVariants(ctx, actions.db.DB(), searchCandidate)
		if err != nil {
			return nil, err
		}
		lexItems = append(lexItems, data...)
	}
	return lexItems, nil
}

// addProxyVariants marks variants having a proxy lemma as deferred (archaic) and appends
// variants of their proxy lemmas (e.g. archaic "transfusní" links "transfúzní",
// so current "transfuzní" and "transfúzní" are appended). Proxy lemmas
// of the appended variants are not followed.
func (actions *Actions) addProxyVariants(ctx context.Context, lexItems []LexItem) ([]LexItem, error) {
	proxyLemmas, err := SearchProxyLemmas(ctx, actions.db.DB(), lexItems)
	if err != nil {
		return nil, err
	}
	proxies := make([]string, 0, len(proxyLemmas))
	for i := range lexItems {
		for _, proxy := range proxyLemmas[i] {
			lexItems[i].IsDeferred = true
			if !slices.Contains(proxies, proxy) {
				proxies = append(proxies, proxy)
			}
		}
	}
	for _, proxy := range proxies {
		data, err := actions.searchTermVariants(ctx, LemmatizedTerm{Term: proxy, Lemma: proxy, Sublemma: proxy})
		if err != nil {
			return nil, err
		}
		lexItems = append(lexItems, data...)
	}
	return lexItems, nil
}

// resolveLexItems finds all lexicon variants of the candidate and its "se"/"si" terms
// (see searchTermVariants) including variants of their proxy lemmas (see addProxyVariants),
// joins their source data and applies source-specific transformations.
func (actions *Actions) resolveLexItems(ctx context.Context, candidate LemmatizedTerm) ([]LexItem, error) {
	db := actions.db.DB()

	lexItems, err := actions.searchTermVariants(ctx, candidate)
	if err != nil {
		return nil, err
	}
	if len(lexItems) == 0 {
		return nil, nil
	}
	lexItems, err = actions.addProxyVariants(ctx, lexItems)
	if err != nil {
		return nil, err
	}
	// the same variant may be found in more sources (e.g. by the group of another term),
	// the variant of the source with the highest priority is kept (see DTIJCR__MergeItems)
	slices.SortStableFunc(lexItems, func(a, b LexItem) int {
		return cmp.Compare(sourcePriorityIndex(actions.sourcePriority, a.VariantSource), sourcePriorityIndex(actions.sourcePriority, b.VariantSource))
	})

	env := TransformEnv{DB: db, SourcePriority: actions.sourcePriority}
	lexItems, err = ApplyTransformations(ctx, env, lexItems, preSourceTransforms...)
	if err != nil {
		return nil, err
	}

	// for each variant, join source data
	for i, item := range lexItems {
		sources, err := SearchSources(ctx, db, item.Key)
		if err != nil {
			return nil, err
		}
		lexItems[i].Sources = sources
	}

	return ApplyTransformations(ctx, env, lexItems, postSourceTransforms...)
}

// matchCorpusEntries joins each lex item with its corpus entry,
// if not found, a new entry with minimal data is created
func (actions *Actions) matchCorpusEntries(
	ctx context.Context,
	corpus corpusRef,
	searchTerm string,
	usedCandidate LemmatizedTerm,
	lexItems []LexItem,
) ([]dictionary.Lemma, error) {
	lexLemmatized, err := LemmatizeTermsWithLex(
		ctx,
		actions.db.DB(),
		collections.SliceMap(lexItems, func(item LexItem, i int) string { return item.Key.Lemma }),
	)
	if err != nil {
		return nil, err
	}

	// all items are searched in corpus dictionaries together,
	// as their matches depend on each other (see searchDictMatches)
	lemmatizedItems := make([]LemmatizedTerm, len(lexItems))
	queries := make([]cqlQuery, len(lexItems))
	traces := make([]CQLTrace, len(lexItems))
	for i, item := range lexItems {
		lemmatized, err := actions.lemmatizeLexItem(ctx, corpus, item.Key.Lemma, lexLemmatized)
		if err != nil {
			return nil, err
		}
		lemmatizedItems[i] = lemmatized
		queries[i] = lexItemQuery(item, lemmatized, &traces[i])
	}
	dictMatches, err := actions.searchCorporaDictMatches(ctx, corpus, queries)
	if err != nil {
		return nil, err
	}

	// the searched form belongs only to the variant the user searched for
	searchedLemma := searchedLexTerm(usedCandidate.Term, searchTerm)

	variants := make([]dictionary.Lemma, 0, len(lexItems))
	for i, item := range lexItems {
		match := dictMatches[corpus.ID][i]
		entry, err := actions.findCorpusEntry(ctx, corpus, item, lemmatizedItems[i], match)
		if err != nil {
			return nil, err
		}

		if entry.ID == entryOriginCorpus {
			attachCorpusSource(&item, entry, match.Entries)
		}
		entry.ID = entryID(entry.ID, i)
		if item.Key.Lemma == searchedLemma {
			ensureSearchedForm(entry, searchTerm, lemmatizedItems[i].Sublemma)
		}
		entry.ExtraData = LexExtraData{
			CorpusId: corpus.ID,
			Variant:  item,
			CQL:      actions.createCQL(corpus.CQLCorpora, queries[i], itemDictMatches(dictMatches, i), &traces[i]),
			Trace:    &traces[i],
		}
		variants = append(variants, *entry)
	}
	return variants, nil
}

// isSearchedSublemma tests whether the user explicitly searched for the corpus entry
// (with a single sublemma), i.e. the searched term (without reflexive particle)
// is its sublemma or a form of the sublemma
func isSearchedSublemma(entry dictionary.Lemma, searchTerm string) bool {
	if len(entry.Sublemmas) == 0 {
		return false
	}
	term, _ := splitReflexive(searchTerm)
	sublemma := entry.Sublemmas[0].Value
	if strings.EqualFold(sublemma, term) {
		return true
	}
	return slices.ContainsFunc(entry.Forms, func(f dictionary.Form) bool {
		return f.Sublemma == sublemma && strings.EqualFold(f.Value, term)
	})
}

// addCorpusSublemmaVariants appends corpus-only variants which share lemma with some
// of the variants but have a different sublemma. Such a variant is added only
// if the user explicitly searched for it (see isSearchedSublemma).
func (actions *Actions) addCorpusSublemmaVariants(ctx context.Context, corpus corpusRef, searchTerm string, variants []dictionary.Lemma) ([]dictionary.Lemma, error) {
	result := make([]dictionary.Lemma, 0, len(variants))
	result = append(result, variants...)

	// variants may share lemma, sublemma and PoS (e.g. homonyms),
	// repeated search would only find already added variants
	type searchKey struct{ lemma, sublemma, pos string }
	searched := make(map[searchKey]struct{}, len(variants))

	for _, variant := range variants {
		if len(variant.Sublemmas) == 0 {
			continue
		}
		currentSublemma := variant.Sublemmas[0].Value
		key := searchKey{variant.Lemma, currentSublemma, variant.PoS}
		if _, ok := searched[key]; ok {
			continue
		}
		searched[key] = struct{}{}
		otherVariants, err := actions.searchOtherCorpusSublemmata(ctx, corpus, key.lemma, key.sublemma, key.pos)
		if err != nil {
			return nil, err
		}
		for _, candidate := range otherVariants {
			if len(candidate.Sublemmas) == 0 {
				continue
			}
			// only corpus variants explicitly searched by the user are added
			if !isSearchedSublemma(candidate, searchTerm) {
				continue
			}
			newSublemma := candidate.Sublemmas[0].Value

			// ignore candidates that are already in results
			// lemma is not compared - entries not found in corpus use lexicon lemma,
			// which may differ from corpus lemma (e.g. lex "rekursivní" vs. corp "rekurzivní")
			resultHasSublema := collections.SliceFindIndex(result, func(item dictionary.Lemma) bool {
				return item.PoS == candidate.PoS &&
					specifiersMatch(tagKeyToSpecifier(item), tagKeyToSpecifier(candidate)) &&
					len(item.Sublemmas) > 0 && item.Sublemmas[0].Value == newSublemma
			}) != -1
			if resultHasSublema {
				continue
			}

			// ignore candidates that can be found in lex dictionary
			if sources, err := SearchAvailableSources(ctx, actions.db.DB(), newSublemma); err != nil {
				return nil, err
			} else if len(sources) != 0 {
				continue
			}

			newVariant, err := actions.newCorpusOnlyVariant(ctx, corpus, candidate, len(result))
			if err != nil {
				return nil, err
			}
			if variantExtra, ok := variant.ExtraData.(LexExtraData); ok {
				newExtra := newVariant.ExtraData.(LexExtraData)
				for source, ids := range variantExtra.Variant.Sources {
					if source == SourceCorpus {
						continue
					}
					newExtra.Variant.Sources[source] = append(newExtra.Variant.Sources[source], ids...)
				}
				newVariant.ExtraData = newExtra
			}

			result = append(result, newVariant)
		}
	}
	return result, nil
}
