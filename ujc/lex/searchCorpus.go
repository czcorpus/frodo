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
	"frodo/dictionary"
	"slices"
	"strings"

	"github.com/czcorpus/cnc-gokit/util"
	"github.com/rs/zerolog/log"
)

// entry origin is used as a prefix of the entry ID
const (
	entryOriginCorpus = "corp"
	entryOriginLex    = "lex"

	// corpus-only variants are a special group,
	// set to something high, but different than other variants
	corpusOnlyGroup = 999

	// tag positions of gender and aspect, the corpus dictionary must be
	// generated with a tag key containing them (e.g. {"N": [1, 3], "V": [1, 13]})
	tagKeyGenderPos   = 3
	tagKeyAspectPos   = 13
	tagKeyNegationPos = 11
	tagLength         = 15

	// tagNegated is a tag value of negated words (on tagKeyNegationPos)
	tagNegated = "N"

	// sebePrefix is a prefix of sublemmas like "sebevědomý" (lemma "vědomý")
	sebePrefix = "sebe"

	// tagGenderMasc is a tag gender of both masculine genders (M or I)
	tagGenderMasc = "Y"
)

// corpusRef identifies the searched corpus, dataset size is loaded once per request,
// CQLCorpora are corpora (including the searched one) to create CQL queries for
type corpusRef struct {
	ID          string
	DatasetSize int
	CQLCorpora  []corpusFeatures
}

func (actions *Actions) loadCorpusRef(ctx context.Context, corpusId string) (corpusRef, error) {
	datasetSize, err := actions.dictActions.GetDatasetSize(corpusId)
	if err != nil {
		return corpusRef{}, err
	}
	corpora, err := actions.loadCQLCorpora(ctx, corpusId)
	if err != nil {
		return corpusRef{}, err
	}
	return corpusRef{ID: corpusId, DatasetSize: int(datasetSize), CQLCorpora: corpora}, nil
}

func entryID(origin string, idx int) string {
	return fmt.Sprintf("%s-%d", origin, idx)
}

// corpusLexKey creates lex key from corpus entry data,
// tag key specifier is used as gender for nouns and as aspect for verbs
func corpusLexKey(lemma string, entry dictionary.Lemma) LexKey {
	specifier := tagKeyToSpecifier(entry)
	gender := util.Ternary(entry.PoS == PosNoun, specifier, "")
	if gender == tagGenderMasc {
		gender = GenderMascAnimInan
	}
	return LexKey{
		Lemma:  lemma,
		Pos:    entry.PoS,
		Gender: gender,
		Aspect: util.Ternary(entry.PoS == PosVerb, specifier, ""),
	}
}

// specifierTagPositions returns tag position of specifier (gender for nouns,
// aspect for verbs) and its allowed values, zero position is returned for other PoS
func specifierTagPositions(pos string) (int, string) {
	switch pos {
	case PosNoun:
		return tagKeyGenderPos, GenderMascAnim + GenderMascInan + GenderFem + GenderNeut + tagGenderMasc
	case PosVerb:
		return tagKeyAspectPos, AspectPerf + AspectImp + AspectBoth
	default:
		return 0, ""
	}
}

// tagKeyToSpecifier extracts specifier (gender for nouns, aspect for verbs)
// from the entry tag key, empty string is returned if not available
func tagKeyToSpecifier(entry dictionary.Lemma) string {
	pos, values := specifierTagPositions(entry.PoS)
	if pos == 0 || len(entry.TagKey) < pos || !strings.Contains(values, entry.TagKey[pos-1:pos]) {
		return ""
	}
	return entry.TagKey[pos-1 : pos]
}

// setTagKeySpecifier sets specifier (gender for nouns, aspect for verbs)
// to the entry tag key, the tag key is created if missing
func setTagKeySpecifier(entry *dictionary.Lemma, specifier string) {
	pos, _ := specifierTagPositions(entry.PoS)
	if pos == 0 {
		return
	}
	if len(entry.TagKey) < pos {
		entry.TagKey = entry.PoS + strings.Repeat("-", tagLength-1)
	}
	key := []byte(entry.TagKey)
	key[pos-1] = cmp.Or(specifier, "-")[0]
	entry.TagKey = string(key)
}

// specifiersMatch tests whether specifiers are compatible,
// empty specifier matches anything, masculine "Y" matches "M" and "I"
func specifiersMatch(spec1, spec2 string) bool {
	return spec1 == "" || spec2 == "" || mergeSpecifiers(spec1, spec2) != ""
}

// mergeSpecifiers creates specifier of merged entries,
// only masculine genders can be merged ("Y"), otherwise specifier is unknown
func mergeSpecifiers(spec1, spec2 string) string {
	if spec1 == spec2 {
		return spec1
	}
	if spec1 != "" && spec2 != "" && strings.Contains("MIY", spec1) && strings.Contains("MIY", spec2) {
		return tagGenderMasc
	}
	return ""
}

// mergeTagKeyVariants merges entries with the same lemma and PoS,
// which differ just by their tag key
func mergeTagKeyVariants(entries []dictionary.Lemma) []dictionary.Lemma {
	result := make([]dictionary.Lemma, 0, len(entries))
	for _, entry := range entries {
		i := slices.IndexFunc(result, func(v dictionary.Lemma) bool {
			return v.Lemma == entry.Lemma && v.PoS == entry.PoS
		})
		if i >= 0 {
			specifier := mergeSpecifiers(tagKeyToSpecifier(result[i]), tagKeyToSpecifier(entry))
			result[i].Merge(entry)
			setTagKeySpecifier(&result[i], specifier)

		} else {
			result = append(result, entry)
		}
	}
	return result
}

// mergeCorpusEntries merges entries found for the sublemma into a single entry,
// entries with different lemmas or PoS are merged with a warning
func mergeCorpusEntries(sublemma, pos string, entries []dictionary.Lemma) *dictionary.Lemma {
	entries = mergeTagKeyVariants(entries)
	if len(entries) == 0 {
		return nil
	}
	if len(entries) > 1 {
		variantInfo := make([]string, 0, len(entries))
		for _, item := range entries {
			variantInfo = append(variantInfo, fmt.Sprintf("%s/%s", item.Lemma, item.PoS))
		}
		log.Warn().
			Str("sublemma", sublemma).
			Str("pos", pos).
			Strs("variants", variantInfo).
			Int("numMatches", len(entries)).
			Msg("Multiple matches found for sublemma in corpus")
		entry := entries[0]
		for _, item := range entries[1:] {
			entry.PoS += item.PoS
		}
		return &entry
	}
	return &entries[0]
}

// searchCorpusEntry finds corpus entry matching lemma, sublemma and PoS
func (actions *Actions) searchCorpusEntry(ctx context.Context, corpus corpusRef, lemma, sublemma, pos string) (*dictionary.Lemma, error) {
	if sublemma == "" {
		return nil, nil
	}
	ans, err := dictionary.Search(
		ctx,
		actions.db,
		corpus.ID,
		dictionary.SearchWithSublemma(sublemma),
		util.Ternary(lemma != "", dictionary.SearchWithLemma(lemma), dictionary.SearchWithNoOp()),
		util.Ternary(pos != "", dictionary.SearchWithPoS(pos), dictionary.SearchWithNoOp()),
		dictionary.SearchWithTagKeyDistinction(),
		dictionary.SearchWithDatasetSizeForIPM(corpus.DatasetSize),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to find sublemma: %w", err)
	}
	return mergeCorpusEntries(sublemma, pos, ans), nil
}

// dictLevel is a level of restrictions a query was found with in the corpus dictionary
type dictLevel int

const (
	dictLevelNotFound dictLevel = iota
	// PoS values, gender and aspect
	dictLevelTags
	// PoS values only
	dictLevelPos
	// no restrictions, any annotation
	dictLevelAny
)

func (l dictLevel) String() string {
	switch l {
	case dictLevelTags:
		return "tags"
	case dictLevelPos:
		return "pos"
	case dictLevelAny:
		return "any"
	default:
		return "notFound"
	}
}

// dictMatch contains corpus dictionary entries of a single-token query
// found with the given level of restrictions, Blocked is set when relaxed
// restrictions found entries found strictly by other queries
type dictMatch struct {
	Level   dictLevel
	Entries []dictionary.Lemma
	Blocked bool
}

// dictQueryToken returns the token of a single-token query
func dictQueryToken(query cqlQuery) (cqlToken, bool) {
	if len(query.Tokens) != 1 || query.Tokens[0].Sublemma == "" {
		return cqlToken{}, false
	}
	return query.Tokens[0], true
}

// relaxedDictLevels returns levels of restrictions to try
// if the token is not found with all of them
func relaxedDictLevels(token cqlToken) []dictLevel {
	levels := make([]dictLevel, 0, 2)
	if token.hasSpecifier() {
		levels = append(levels, dictLevelPos)
	}
	if token.Pos != "" {
		levels = append(levels, dictLevelAny)
	}
	return levels
}

func dictEntryKey(entry dictionary.Lemma) string {
	return entry.Lemma + "/" + entry.PoS + "/" + entry.TagKey
}

func (actions *Actions) searchDictEntries(ctx context.Context, corpusId string, datasetSize int, token cqlToken, level dictLevel) ([]dictionary.Lemma, error) {
	tagKeyPattern := util.Ternary(level == dictLevelTags, createTagKeyPattern(token), "")
	pos := util.Ternary(level != dictLevelAny, token.Pos, "")
	ans, err := dictionary.Search(
		ctx,
		actions.db,
		corpusId,
		dictionary.SearchWithSublemma(token.Sublemma),
		util.Ternary(pos != "", dictionary.SearchWithPoS(pos), dictionary.SearchWithNoOp()),
		util.Ternary(tagKeyPattern != "", dictionary.SearchWithTagKey(tagKeyPattern), dictionary.SearchWithNoOp()),
		dictionary.SearchWithTagKeyDistinction(),
		dictionary.SearchWithDatasetSizeForIPM(datasetSize),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to search corpus dictionary: %w", err)
	}
	return ans, nil
}

// dictSearch searches the token in the corpus dictionary with the level of restrictions
type dictSearch func(token cqlToken, level dictLevel) ([]dictionary.Lemma, error)

// findDictMatches finds single-token queries in the corpus dictionary. Queries are searched
// with all their restrictions (PoS, gender, aspect) first, restrictions of queries not found
// are removed step by step. Entries found with all restrictions by other queries
// (e.g. masculine variant of the word) are not used for relaxed queries.
func findDictMatches(queries []cqlQuery, search dictSearch) ([]dictMatch, error) {
	matches := make([]dictMatch, len(queries))
	strictEntries := make(map[string]struct{})
	for i, query := range queries {
		token, ok := dictQueryToken(query)
		if !ok {
			continue
		}
		entries, err := search(token, dictLevelTags)
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			matches[i] = dictMatch{Level: dictLevelTags, Entries: entries}
			for _, entry := range entries {
				strictEntries[dictEntryKey(entry)] = struct{}{}
			}
		}
	}

	for i, query := range queries {
		token, ok := dictQueryToken(query)
		if !ok || matches[i].Level != dictLevelNotFound {
			continue
		}
		for _, level := range relaxedDictLevels(token) {
			entries, err := search(token, level)
			if err != nil {
				return nil, err
			}
			if len(entries) == 0 {
				continue
			}
			// more relaxed levels would find the other query entries too
			if slices.ContainsFunc(entries, func(entry dictionary.Lemma) bool {
				_, ok := strictEntries[dictEntryKey(entry)]
				return ok
			}) {
				matches[i].Blocked = true
				break
			}
			matches[i] = dictMatch{Level: level, Entries: entries}
			break
		}
	}
	return matches, nil
}

// searchDictMatches finds single-token queries in the corpus dictionary (see findDictMatches)
func (actions *Actions) searchDictMatches(ctx context.Context, corpusId string, datasetSize int, queries []cqlQuery) ([]dictMatch, error) {
	return findDictMatches(queries, func(token cqlToken, level dictLevel) ([]dictionary.Lemma, error) {
		return actions.searchDictEntries(ctx, corpusId, datasetSize, token, level)
	})
}

// searchCorporaDictMatches searches queries in dictionaries of the searched corpus
// and the CQL corpora, matches are mapped by corpus ID
func (actions *Actions) searchCorporaDictMatches(ctx context.Context, corpus corpusRef, queries []cqlQuery) (map[string][]dictMatch, error) {
	result := make(map[string][]dictMatch, len(corpus.CQLCorpora)+1)
	matches, err := actions.searchDictMatches(ctx, corpus.ID, corpus.DatasetSize, queries)
	if err != nil {
		return nil, err
	}
	result[corpus.ID] = matches
	for _, cqlCorpus := range corpus.CQLCorpora {
		if _, ok := result[cqlCorpus.ID]; ok || !cqlCorpus.HasDict {
			continue
		}
		matches, err := actions.searchDictMatches(ctx, cqlCorpus.ID, 0, queries)
		if err != nil {
			return nil, err
		}
		result[cqlCorpus.ID] = matches
	}
	return result, nil
}

// itemDictMatches returns matches of the i-th query mapped by corpus ID
func itemDictMatches(matches map[string][]dictMatch, i int) map[string]dictMatch {
	result := make(map[string]dictMatch, len(matches))
	for corpusId, corpusMatches := range matches {
		result[corpusId] = corpusMatches[i]
	}
	return result
}

func (actions *Actions) searchOtherCorpusSublemmata(ctx context.Context, corpus corpusRef, lemma, sublemma, pos string) ([]dictionary.Lemma, error) {
	if sublemma == "" {
		return nil, nil
	}

	ans, err := dictionary.Search(
		ctx,
		actions.db,
		corpus.ID,
		util.Ternary(lemma != "", dictionary.SearchWithLemma(lemma), dictionary.SearchWithNoOp()),
		dictionary.SearchWithoutSublemma(sublemma),
		util.Ternary(pos != "", dictionary.SearchWithPoS(pos), dictionary.SearchWithNoOp()),
		dictionary.SearchWithTagKeyDistinction(),
		dictionary.SearchWithDatasetSizeForIPM(corpus.DatasetSize),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to find sublemma: %w", err)
	}
	return filterDerivedEntries(splitBySublemma(ans)), nil
}

// isNegatedEntry tests whether the entry is negated (tag `..........N....`),
// the corpus dictionary must be generated with a tag key containing negation position
func isNegatedEntry(entry dictionary.Lemma) bool {
	return len(entry.TagKey) >= tagKeyNegationPos &&
		entry.TagKey[tagKeyNegationPos-1:tagKeyNegationPos] == tagNegated
}

// isSebeEntry tests whether the entry has "sebe" prefixed sublemma
// while its lemma is not prefixed (`[sublemma="sebe.*" & lemma!="sebe.*"]`)
func isSebeEntry(entry dictionary.Lemma) bool {
	if strings.HasPrefix(entry.Lemma, sebePrefix) {
		return false
	}
	return slices.ContainsFunc(entry.Sublemmas, func(s dictionary.Sublemma) bool {
		return strings.HasPrefix(s.Value, sebePrefix)
	})
}

// filterDerivedEntries removes negated entries and entries with "sebe" prefixed sublemma,
// entries are expected to have a single sublemma (see splitBySublemma)
func filterDerivedEntries(entries []dictionary.Lemma) []dictionary.Lemma {
	return slices.DeleteFunc(entries, func(entry dictionary.Lemma) bool {
		return isNegatedEntry(entry) || isSebeEntry(entry)
	})
}

// searchCorpusOnlyEntries searches the corpus for the term (as word, lemma or sublemma)
// and returns found entries as corpus-only variants, one per sublemma
func (actions *Actions) searchCorpusOnlyEntries(ctx context.Context, corpus corpusRef, searchTerm string) ([]dictionary.Lemma, error) {
	ans, err := dictionary.Search(
		ctx,
		actions.db,
		corpus.ID,
		dictionary.SearchWithAnyValue(searchTerm),
		dictionary.SearchWithDatasetSizeForIPM(corpus.DatasetSize),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to search corpus entries: %w", err)
	}
	entries := splitBySublemma(ans)
	result := make([]dictionary.Lemma, 0, len(entries))
	for _, entry := range entries {
		if len(entry.Sublemmas) == 0 {
			continue
		}
		variant, err := actions.newCorpusOnlyVariant(ctx, corpus, entry, len(result))
		if err != nil {
			return nil, err
		}
		result = append(result, variant)
	}
	return result, nil
}

// newCorpusOnlyVariant turns corpus entry (with a single sublemma) into a variant
// that has no lexicon counterpart
func (actions *Actions) newCorpusOnlyVariant(ctx context.Context, corpus corpusRef, entry dictionary.Lemma, idx int) (dictionary.Lemma, error) {
	query := corpusEntryQuery(entry)
	dictMatches, err := actions.searchCorporaDictMatches(ctx, corpus, []cqlQuery{query})
	if err != nil {
		return dictionary.Lemma{}, err
	}
	trace := &CQLTrace{Query: query.clone()}
	cql := actions.createCQL(corpus.CQLCorpora, query, itemDictMatches(dictMatches, 0), trace)
	entry.ID = entryID(entryOriginCorpus, idx)
	key := corpusLexKey(entry.Sublemmas[0].Value, entry)
	entry.ExtraData = LexExtraData{
		CorpusId: corpus.ID,
		Variant: LexItem{
			Key:           key,
			PosSource:     SourceCorpus,
			VariantSource: SourceCorpus,
			Sources:       map[Source][]LexID{SourceCorpus: {{Key: key}}},
			Group:         corpusOnlyGroup,
		},
		CQL:   cql,
		Trace: trace,
	}
	return entry, nil
}

// splitBySublemma expands corpus entries to have one entry per sublemma,
// with forms filtered to only those matching the sublemma
func splitBySublemma(ans []dictionary.Lemma) []dictionary.Lemma {
	results := make([]dictionary.Lemma, 0, len(ans))
	for _, item := range ans {
		for _, sublemma := range item.Sublemmas {
			entry := item
			entry.Sublemmas = []dictionary.Sublemma{sublemma}
			if len(entry.Forms) > 0 {
				filteredForms := make([]dictionary.Form, 0, len(entry.Forms))
				for _, form := range entry.Forms {
					if form.Sublemma == "" || form.Sublemma == sublemma.Value {
						filteredForms = append(filteredForms, form)
					}
				}
				entry.Forms = filteredForms
			}
			results = append(results, entry)
		}
	}
	return results
}

func (actions *Actions) mergeMultiWordCorpusEntries(item LexItem, corpusEntries []*dictionary.Lemma) *dictionary.Lemma {
	mergedSublemmas := make([]string, 0, len(corpusEntries))
	mergedLemmas := make([]string, 0, len(corpusEntries))
	mergedPos := make([]string, 0, len(corpusEntries))
	mergedTagKeys := make([]string, 0, len(corpusEntries))
	allCorp := true
	for _, subentry := range corpusEntries {
		if allCorp && subentry.ID != entryOriginCorpus {
			allCorp = false
		}
		mergedLemmas = append(mergedLemmas, subentry.Lemma)
		mergedPos = append(mergedPos, subentry.PoS)
		mergedTagKeys = append(mergedTagKeys, subentry.TagKey)
		if len(subentry.Sublemmas) > 0 && subentry.Sublemmas[0].Value != "" {
			mergedSublemmas = append(mergedSublemmas, subentry.Sublemmas[0].Value)
		} else if subentry.Lemma != "" {
			mergedSublemmas = append(mergedSublemmas, subentry.Lemma)
		}
	}
	mergedLemmaText := strings.Join(mergedLemmas, " ")
	mergedSublemmaText := strings.Join(mergedSublemmas, " ")
	return &dictionary.Lemma{
		ID:        util.Ternary(allCorp, entryOriginCorpus, entryOriginLex),
		Lemma:     mergedLemmaText,
		PoS:       strings.Join(mergedPos, " "),
		TagKey:    strings.Join(mergedTagKeys, " "),
		Forms:     []dictionary.Form{{Value: item.Key.Lemma, Sublemma: mergedSublemmaText}},
		Sublemmas: []dictionary.Sublemma{{Value: mergedSublemmaText}},
	}
}

// lemmatizeLexItem finds lemma and sublemma of the lexicon lemma,
// lexicon lemmatization (loaded in advance) is preferred, corpus is used as a fallback
func (actions *Actions) lemmatizeLexItem(ctx context.Context, corpus corpusRef, lemma string, lexLemmatized map[string]LemmatizedTerm) (LemmatizedTerm, error) {
	if lemmatized, ok := lexLemmatized[lemma]; ok {
		return lemmatized, nil
	}
	lemmatizedTerms, err := LemmatizeTermWithCorpus(ctx, actions.db.DB(), corpus.ID, lemma)
	if err != nil {
		return LemmatizedTerm{}, err
	}
	if len(lemmatizedTerms) > 0 {
		return lemmatizedTerms[0], nil
	}
	return LemmatizedTerm{Term: lemma, Lemma: lemma, Sublemma: lemma}, nil
}

// createTagKeyPattern creates a regular expression matching corpus tag keys
// with PoS values, gender and aspect of the token, missing values match anything
// (biaspectual verbs are not restricted)
func createTagKeyPattern(token cqlToken) string {
	if token.Pos == "" {
		return ""
	}
	gender := util.Ternary(token.Gender == tagGenderMasc, "[MI]", token.Gender)
	aspect := util.Ternary(restrictsAspect(token.Aspect), token.Aspect, "")
	return fmt.Sprintf("^[%s].%s.........%s..", token.Pos, cmp.Or(gender, "."), cmp.Or(aspect, "."))
}

// fieldAt returns i-th field or the default value if missing
func fieldAt(fields []string, i int, def string) string {
	if i < len(fields) {
		return fields[i]
	}
	return def
}

// findCorpusEntry finds corpus entry for the lex item. Single words use entries found
// in the corpus dictionary (see searchDictMatches), multi-word terms are searched
// word by word and merged into a single entry. Words not found in corpus are replaced
// with minimal entries created from lexicon data.
func (actions *Actions) findCorpusEntry(ctx context.Context, corpus corpusRef, item LexItem, lemmatized LemmatizedTerm, match dictMatch) (*dictionary.Lemma, error) {
	multiWord := lemmatized.isMultiWord()
	specifier := util.Ternary(multiWord, "", corpusSpecifier(item.Key))
	// use lemmatized term only for multi-word terms, otherwise use the lemma from lexicon
	lemmas := strings.Fields(lemmatized.Lemma)
	sublemmas := strings.Fields(util.Ternary(multiWord, lemmatized.Sublemma, item.Key.Lemma))
	pos := util.Ternary(multiWord, "", item.Key.Pos)

	if len(sublemmas) == 0 {
		return newLexEntry(item.Key.Lemma, pos, specifier), nil
	}
	if !multiWord && len(sublemmas) == 1 {
		entry := mergeCorpusEntries(sublemmas[0], pos, match.Entries)
		return corpusOrLexEntry(entry, sublemmas[0], pos, specifier), nil
	}

	entries := make([]*dictionary.Lemma, 0, len(sublemmas))
	for i, sublemma := range sublemmas {
		lemma := ""
		if multiWord {
			lemma = fieldAt(lemmas, i, sublemma)
		}
		entry, err := actions.searchCorpusEntry(ctx, corpus, lemma, sublemma, pos)
		if err != nil {
			return nil, err
		}
		entries = append(entries, corpusOrLexEntry(entry, sublemma, pos, specifier))
	}

	if len(entries) == 1 {
		return entries[0], nil
	}
	return actions.mergeMultiWordCorpusEntries(item, entries), nil
}

// corpusOrLexEntry marks the found corpus entry,
// a minimal lex entry is created if the entry is missing
func corpusOrLexEntry(entry *dictionary.Lemma, value, pos, specifier string) *dictionary.Lemma {
	if entry == nil {
		return newLexEntry(value, pos, specifier)
	}
	entry.ID = entryOriginCorpus
	if tagKeyToSpecifier(*entry) == "" {
		setTagKeySpecifier(entry, specifier)
	}
	return entry
}

// corpusSpecifier converts lexicon gender/aspect to corpus specifier,
// corpus uses "Y" for both "B" and "U" masculine genders
func corpusSpecifier(key LexKey) string {
	if key.Gender == GenderMascAnimInan || key.Gender == GenderMascUnknown {
		return tagGenderMasc
	}
	return cmp.Or(key.Gender, key.Aspect)
}

// newLexEntry creates minimal entry for a term not found in corpus
func newLexEntry(value, pos, specifier string) *dictionary.Lemma {
	entry := &dictionary.Lemma{
		ID:        entryOriginLex,
		Lemma:     value,
		PoS:       pos,
		Forms:     []dictionary.Form{{Value: value, Sublemma: value}},
		Sublemmas: []dictionary.Sublemma{{Value: value}},
	}
	if specifier != "" {
		setTagKeySpecifier(entry, specifier)
	}
	return entry
}

// asReflexiveVerb turns merged reflexive verb entry ("smát se", PoS "V P")
// into a single verb entry, other entries are returned unchanged
func asReflexiveVerb(entry dictionary.Lemma) dictionary.Lemma {
	pos := strings.Fields(entry.PoS)
	sublemmas := strings.Fields(entry.Sublemmas[0].Value)
	if len(pos) == 2 && pos[0] == PosVerb && len(sublemmas) == 2 && slices.Contains(reflexiveParticles, sublemmas[1]) {
		entry.PoS = PosVerb
		entry.TagKey = fieldAt(strings.Fields(entry.TagKey), 0, "")
	}
	return entry
}

// corpusSourceIDs creates unique source IDs of corpus entries found for the sublemma,
// entries without specifier get the specifier of the merged entry
func corpusSourceIDs(sublemma, specifier string, found []dictionary.Lemma) []LexID {
	ids := make([]LexID, 0, len(found))
	for _, entry := range found {
		if tagKeyToSpecifier(entry) == "" {
			setTagKeySpecifier(&entry, specifier)
		}
		key := corpusLexKey(sublemma, entry)
		if !slices.ContainsFunc(ids, func(id LexID) bool { return id.Key == key }) {
			ids = append(ids, LexID{Key: key})
		}
	}
	return ids
}

// attachCorpusSource adds the corpus entry as a source of the lex item, sources
// reflect the entries originally found in corpus (merged into the entry),
// the merged entry itself is used if they are not available (multi-word terms)
func attachCorpusSource(item *LexItem, entry *dictionary.Lemma, found []dictionary.Lemma) {
	keyEntry := asReflexiveVerb(*entry)
	sublemma := entry.Sublemmas[0].Value
	if len(found) > 0 {
		item.Sources[SourceCorpus] = corpusSourceIDs(sublemma, tagKeyToSpecifier(*entry), found)
	} else {
		item.Sources[SourceCorpus] = []LexID{{Key: corpusLexKey(sublemma, keyEntry)}}
	}
	// use corpus PoS if pos source is unknown,
	// merged multi-word PoS (e.g. "N A") is not meaningful
	if item.PosSource == SourceEmpty && !strings.Contains(keyEntry.PoS, " ") {
		item.PosSource = SourceCorpus
	}
}

// ensureSearchedForm adds the searched term to forms of the entry if the form is missing
func ensureSearchedForm(entry *dictionary.Lemma, searchTerm, formSublemma string) {
	hasForm := slices.ContainsFunc(entry.Forms, func(f dictionary.Form) bool {
		return f.Value == searchTerm
	})
	if !hasForm {
		entry.Forms = append(entry.Forms, dictionary.Form{Value: searchTerm, Sublemma: formSublemma})
	}
}
