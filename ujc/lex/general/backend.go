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

package general

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/rs/zerolog/log"
)

const (
	// termBatchSize is the number of lex terms lemmatized and inserted at once
	termBatchSize = 1000
	// partLookupBatchSize is the number of term parts searched in corpus with one query
	partLookupBatchSize = 1000
)

type lemmatizedTerm struct {
	Term     string
	Lemma    string
	Sublemma string
}

type partLemma struct {
	Lemma    string
	Sublemma string
}

// lookupPartLemmas finds lemma and sublemma of each of the parts in the corpus.
// The most frequent match is used, unless there is a match with sublemma
// equal to the part. Parts not found in the corpus are missing in the result.
func lookupPartLemmas(ctx context.Context, tx *sql.Tx, corpname string, parts []string) (map[string]partLemma, error) {
	result := make(map[string]partLemma, len(parts))
	for start := 0; start < len(parts); start += partLookupBatchSize {
		batch := parts[start:min(start+partLookupBatchSize, len(parts))]
		// searched parts are joined as a derived table, so each row can be
		// assigned to its part using the same comparison as for a single part
		var partsTable strings.Builder
		args := make([]any, len(batch))
		for i, part := range batch {
			if i == 0 {
				partsTable.WriteString("SELECT ? AS part")
			} else {
				partsTable.WriteString(" UNION ALL SELECT ?")
			}
			args[i] = part
		}
		rows, err := tx.QueryContext(
			ctx,
			fmt.Sprintf(
				"SELECT p.part, w.lemma, w.sublemma "+
					"FROM (%s) AS p "+
					"JOIN %s_term_search AS ts ON ts.value_lc = LOWER(p.part) "+
					"JOIN %s_word AS w ON ts.word_id = w.id "+
					"ORDER BY p.part, w.count DESC",
				partsTable.String(), corpname, corpname,
			),
			args...,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to lemmatize parts: %w", err)
		}
		exact := make(map[string]bool, len(batch))
		for rows.Next() {
			var part, lemma, sublemma string
			if err := rows.Scan(&part, &lemma, &sublemma); err != nil {
				rows.Close()
				return nil, fmt.Errorf("failed to lemmatize parts: %w", err)
			}
			if exact[part] {
				continue
			}
			if part == sublemma {
				result[part] = partLemma{Lemma: lemma, Sublemma: sublemma}
				exact[part] = true
			} else if _, ok := result[part]; !ok {
				result[part] = partLemma{Lemma: lemma, Sublemma: sublemma}
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("failed to lemmatize parts: %w", err)
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("failed to close rows of lemmatized parts: %w", err)
		}
	}
	return result, nil
}

// lemmatizeLexTerm lemmatizes the term part by part, if any part
// is not found, lemma and sublemma are left empty
func lemmatizeLexTerm(term string, partLemmas map[string]partLemma) lemmatizedTerm {
	result := lemmatizedTerm{Term: term}
	parts := strings.Fields(term)
	if len(parts) == 0 {
		return result
	}
	lemmaParts := make([]string, 0, len(parts))
	sublemmaParts := make([]string, 0, len(parts))
	for _, part := range parts {
		pl, ok := partLemmas[part]
		if !ok || pl.Lemma == "" || pl.Sublemma == "" {
			return result
		}
		lemmaParts = append(lemmaParts, pl.Lemma)
		sublemmaParts = append(sublemmaParts, pl.Sublemma)
	}
	result.Lemma = strings.Join(lemmaParts, " ")
	result.Sublemma = strings.Join(sublemmaParts, " ")
	return result
}

// lemmatizeLexTerms lemmatizes all the terms with the corpus
func lemmatizeLexTerms(ctx context.Context, tx *sql.Tx, corpname string, terms []string) ([]lemmatizedTerm, error) {
	parts := make([]string, 0, len(terms))
	seen := make(map[string]struct{}, len(terms))
	for _, term := range terms {
		for _, part := range strings.Fields(term) {
			if _, ok := seen[part]; !ok {
				seen[part] = struct{}{}
				parts = append(parts, part)
			}
		}
	}
	partLemmas, err := lookupPartLemmas(ctx, tx, corpname, parts)
	if err != nil {
		return nil, err
	}
	result := make([]lemmatizedTerm, len(terms))
	for i, term := range terms {
		result[i] = lemmatizeLexTerm(term, partLemmas)
	}
	return result, nil
}

func insertLexSearchRows(ctx context.Context, tx *sql.Tx, data []lemmatizedTerm) error {
	if len(data) == 0 {
		return nil
	}
	var insTpl strings.Builder
	args := make([]any, 0, len(data)*6)
	for i, lTerm := range data {
		if i > 0 {
			insTpl.WriteString(", ")
		}
		insTpl.WriteString("(?, ?, ?, LOWER(?), LOWER(?), LOWER(?))")
		lemma := sql.NullString{String: lTerm.Lemma, Valid: lTerm.Lemma != ""}
		sublemma := sql.NullString{String: lTerm.Sublemma, Valid: lTerm.Sublemma != ""}
		args = append(args, lTerm.Term, lemma, sublemma, lTerm.Term, lemma, sublemma)
	}
	if _, err := tx.ExecContext(
		ctx,
		"INSERT INTO lex_search (term, lemma, sublemma, term_lc, lemma_lc, sublemma_lc) VALUES "+insTpl.String(),
		args...,
	); err != nil {
		return fmt.Errorf("failed to insert lex search rows: %w", err)
	}
	return nil
}

func printProgress(done, total int) {
	percent := 100.0
	if total > 0 {
		percent = float64(done) * 100.0 / float64(total)
	}
	barLen := 30
	filled := min(int(percent*float64(barLen)/100.0), barLen)
	fmt.Printf("\r[%s%s] %d/%d %.0f%%",
		strings.Repeat("=", filled),
		strings.Repeat(" ", barLen-filled),
		done,
		total,
		percent,
	)
}

func GenerateLexSearchTable(ctx context.Context, tx *sql.Tx, corpname string) error {
	log.Info().Msg("Cleaning old data...")
	if _, err := tx.ExecContext(ctx, "DELETE FROM lex_search"); err != nil {
		return fmt.Errorf("failed to reset lex_search: %w", err)
	}

	log.Info().Msg("Getting dictionary terms...")
	rows, err := tx.QueryContext(
		ctx,
		"SELECT DISTINCT lemma FROM lex_dictionary ORDER BY lemma",
	)
	if err != nil {
		return fmt.Errorf("failed to select distinct lex dictionary terms: %w", err)
	}

	terms := make([]string, 0)
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			rows.Close()
			return fmt.Errorf("failed to scan term: %w", err)
		}
		terms = append(terms, term)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("failed to iterate lex_dictionary rows: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("failed to close lex_dictionary rows: %w", err)
	}

	log.Info().Msg("Lemmatization in progress...")
	totalTerms := len(terms)
	for start := 0; start < totalTerms; start += termBatchSize {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := terms[start:min(start+termBatchSize, totalTerms)]
		lTerms, err := lemmatizeLexTerms(ctx, tx, corpname, batch)
		if err != nil {
			return err
		}
		if err := insertLexSearchRows(ctx, tx, lTerms); err != nil {
			return err
		}
		printProgress(start+len(batch), totalTerms)
	}
	fmt.Println()
	return nil
}

// GenerateLexSuggestionsTable fills lex_suggestions (used for typo suggestions)
// with distinct lemmas of lex_dictionary
func GenerateLexSuggestionsTable(ctx context.Context, tx *sql.Tx) error {
	log.Info().Msg("Cleaning old data...")
	if _, err := tx.ExecContext(ctx, "DELETE FROM lex_suggestions"); err != nil {
		return fmt.Errorf("failed to reset lex_suggestions: %w", err)
	}
	log.Info().Msg("Filling suggestions terms...")
	if _, err := tx.ExecContext(ctx, "INSERT INTO lex_suggestions (lemma) SELECT DISTINCT lemma FROM lex_dictionary"); err != nil {
		return fmt.Errorf("failed to fill lex_suggestions: %w", err)
	}
	return nil
}
