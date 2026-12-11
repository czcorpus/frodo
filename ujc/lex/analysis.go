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
)

// DictRecord is a single lex_dictionary record, it is comparable,
// so it can be used as a map key
type DictRecord struct {
	Source  Source
	ID      string
	Homonym int
	Key     LexKey
}

// LoadDictRecords loads all lex_dictionary records
func LoadDictRecords(ctx context.Context, db *sql.DB) ([]DictRecord, error) {
	rows, err := db.QueryContext(
		ctx,
		"SELECT source, external_id, homonym, lemma, pos, gender, aspect, uninflected, plurality FROM lex_dictionary",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load dictionary records: %w", err)
	}
	defer rows.Close()
	result := make([]DictRecord, 0, 200000)
	for rows.Next() {
		var rec DictRecord
		var gender, aspect sql.NullString
		if err := rows.Scan(&rec.Source, &rec.ID, &rec.Homonym, &rec.Key.Lemma, &rec.Key.Pos, &gender, &aspect, &rec.Key.Uninflected, &rec.Key.Plurality); err != nil {
			return nil, fmt.Errorf("failed to scan dictionary record: %w", err)
		}
		rec.Key.Gender = gender.String
		rec.Key.Aspect = aspect.String
		result = append(result, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read dictionary records: %w", err)
	}
	return result, nil
}

// ReachedRecords returns all records present in sources of the variants
func ReachedRecords(variants []LexItem) []DictRecord {
	result := make([]DictRecord, 0, len(variants)*2)
	for _, variant := range variants {
		for source, ids := range variant.Sources {
			if source == SourceCorpus {
				continue
			}
			for _, id := range ids {
				key := id.Key
				key.Lemma = variant.Key.Lemma
				result = append(result, DictRecord{Source: source, ID: id.ID, Homonym: id.Homonym, Key: key})
			}
		}
	}
	return result
}

// ResolveLexTerm resolves lexicon variants of the term the same way as the search does
// when the term is searched exactly (without corpus data). Nil is returned
// if the term is not in the lexicon.
func (actions *Actions) ResolveLexTerm(ctx context.Context, term string) ([]LexItem, error) {
	source, err := actions.findMainSource(ctx, term)
	if err != nil {
		return nil, err
	}
	if source == "" {
		return nil, nil
	}
	return actions.resolveLexItems(ctx, LemmatizedTerm{Term: term, Lemma: term, Sublemma: term, Source: source})
}
