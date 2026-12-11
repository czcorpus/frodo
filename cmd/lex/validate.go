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

package main

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"frodo/cnf"
	"frodo/db/mysql"
	"frodo/ujc/lex"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/rs/zerolog/log"
)

// runValidation checks lemmas of all dictionary records. Found issues are written
// to stdout as TSV. It returns false if there are any issues.
func runValidation(configPath string) (bool, error) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conf := cnf.LoadConfig(configPath)
	db, err := mysql.OpenDB(*conf.LiveAttrs.DB)
	if err != nil {
		return false, err
	}
	records, err := lex.LoadDictRecords(ctx, db.DB())
	if err != nil {
		return false, err
	}
	slices.SortFunc(records, func(a, b lex.DictRecord) int {
		return cmp.Or(
			cmp.Compare(a.Source, b.Source),
			cmp.Compare(a.Key.Lemma, b.Key.Lemma),
			cmp.Compare(a.ID, b.ID),
		)
	})

	type issueGroup struct {
		source lex.Source
		issue  lex.LemmaError
	}
	counts := make(map[issueGroup]int)
	var invalidRecords int
	w := bufio.NewWriter(os.Stdout)
	fmt.Fprintln(w, "source\texternal_id\tlemma\tissue\tdetail")
	for _, rec := range records {
		issues := lex.ValidateLemma(rec.Key.Lemma)
		if len(issues) > 0 {
			invalidRecords++
		}
		for _, issue := range issues {
			counts[issueGroup{rec.Source, issue.Type}]++
			// the lemma is quoted to make whitespaces visible
			fmt.Fprintf(w, "%s\t%s\t%q\t%s\t%s\n", rec.Source, rec.ID, rec.Key.Lemma, issue.Type, issue.Detail)
		}
	}
	if err := w.Flush(); err != nil {
		return false, fmt.Errorf("failed to write issues: %w", err)
	}

	groups := make([]issueGroup, 0, len(counts))
	for g := range counts {
		groups = append(groups, g)
	}
	slices.SortFunc(groups, func(a, b issueGroup) int {
		return cmp.Or(cmp.Compare(a.source, b.source), cmp.Compare(a.issue, b.issue))
	})
	for _, g := range groups {
		log.Warn().Str("source", string(g.source)).Str("issue", string(g.issue)).Int("count", counts[g]).Msg("found issues")
	}
	log.Info().Int("records", len(records)).Int("invalidRecords", invalidRecords).Msg("validation finished")
	return invalidRecords == 0, nil
}
