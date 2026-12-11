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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/rs/zerolog/log"
)

type unreachableArgs struct {
	configPath string
	outDir     string
	workers    int
	limit      int
}

// unreachableRecord is a dictionary record never shown in any search result
type unreachableRecord struct {
	rec lex.DictRecord
	// mainSource is the source used for variants when the record's lemma is searched
	mainSource lex.Source
	// mainKeys are keys of the main source records with the same lemma
	mainKeys []lex.LexKey
	// diff lists attributes in which the record differs from the closest main source record
	diff string
	// shown describes variants displayed when the record's lemma is searched
	shown string
}

// fmtKey formats the key as PoS with gender/aspect and non-default flags, e.g. "N/F", "V/P", "A,uninfl"
func fmtKey(key lex.LexKey) string {
	var sb strings.Builder
	sb.WriteString(key.Pos)
	if key.Gender != "" {
		sb.WriteString("/" + key.Gender)
	}
	if key.Aspect != "" {
		sb.WriteString("/" + key.Aspect)
	}
	switch key.Uninflected {
	case lex.UninflectedTrue:
		sb.WriteString(",uninfl")
	}
	switch key.Plurality {
	case lex.PluralityPlural:
		sb.WriteString(",pl")
	case lex.PluralityAlways:
		sb.WriteString(",pl-always")
	case lex.PluralityUsually:
		sb.WriteString(",pl-usually")
	case lex.PluralityOnly:
		sb.WriteString(",pl-only")
	}
	return sb.String()
}

func dtijcrPos(pos string) bool {
	switch pos {
	case lex.PosDTIJ, lex.PosAdv, lex.PosPart, lex.PosInter, lex.PosConj, lex.PosPrep, lex.PosNum:
		return true
	}
	return false
}

// posCompatible approximates PoS matching of the search (see lex.SearchSources),
// unknown PoS is handled by keyDiff
func posCompatible(a, b string) bool {
	return a == b || (dtijcrPos(a) && dtijcrPos(b))
}

// keyDiff lists attributes of a and b that would prevent their matching in search
func keyDiff(a, b lex.LexKey) []string {
	diff := make([]string, 0, 5)
	// unknown PoS matches any record regardless of its other attributes (see lex.SearchSources)
	if a.Pos == lex.PosUnkn || b.Pos == lex.PosUnkn {
		return diff
	}
	if !posCompatible(a.Pos, b.Pos) {
		diff = append(diff, "pos")
	}
	if a.Gender != b.Gender && a.Gender != lex.GenderUnknown && b.Gender != lex.GenderUnknown {
		masc := func(g string) bool {
			return g == lex.GenderMascAnim || g == lex.GenderMascInan || g == lex.GenderMascAnimInan || g == lex.GenderMascUnknown
		}
		if !(masc(a.Gender) && masc(b.Gender) && (a.Gender == lex.GenderMascUnknown || b.Gender == lex.GenderMascUnknown)) {
			diff = append(diff, "gender")
		}
	}
	if a.Aspect != b.Aspect && a.Aspect != lex.AspectUnknown && b.Aspect != lex.AspectUnknown {
		diff = append(diff, "aspect")
	}
	if a.Uninflected != b.Uninflected && a.Uninflected != lex.UninflectedUnknown && b.Uninflected != lex.UninflectedUnknown {
		diff = append(diff, "uninflected")
	}
	if a.Plurality != b.Plurality && a.Plurality != lex.PluralityUnknown && b.Plurality != lex.PluralityUnknown {
		diff = append(diff, "plurality")
	}
	return diff
}

// closestDiff returns the smallest difference of the key from any of the keys
func closestDiff(key lex.LexKey, others []lex.LexKey) string {
	var best []string
	for i, other := range others {
		d := keyDiff(key, other)
		if i == 0 || len(d) < len(best) {
			best = d
		}
	}
	if len(best) == 0 {
		return "none"
	}
	return strings.Join(best, "+")
}

func fmtVariants(variants []lex.LexItem) string {
	parts := make([]string, 0, len(variants))
	for _, v := range variants {
		sources := make([]string, 0, len(v.Sources))
		for s, ids := range v.Sources {
			if len(ids) > 0 && s != lex.SourceCorpus {
				sources = append(sources, string(s))
			}
		}
		slices.Sort(sources)
		parts = append(parts, fmt.Sprintf("%s %s [%s]", v.Key.Lemma, fmtKey(v.Key), strings.Join(sources, ",")))
	}
	return strings.Join(parts, "; ")
}

func runUnreachableAnalysis(args unreachableArgs) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conf := cnf.LoadConfig(args.configPath)
	db, err := mysql.OpenDB(*conf.LiveAttrs.DB)
	if err != nil {
		return err
	}
	priority := conf.UJC.SourcePriority
	if len(priority) == 0 {
		return fmt.Errorf("ujc.sourcePriority not configured")
	}
	actions := lex.NewActions(db, nil, conf.CorporaSetup, priority, nil, nil, nil)

	log.Info().Msg("loading dictionary records")
	records, err := lex.LoadDictRecords(ctx, db.DB())
	if err != nil {
		return err
	}
	byLemma := make(map[string][]lex.DictRecord)
	for _, rec := range records {
		byLemma[rec.Key.Lemma] = append(byLemma[rec.Key.Lemma], rec)
	}
	lemmas := make([]string, 0, len(byLemma))
	for lemma := range byLemma {
		lemmas = append(lemmas, lemma)
	}
	slices.Sort(lemmas)
	if args.limit > 0 && args.limit < len(lemmas) {
		lemmas = lemmas[:args.limit]
	}
	log.Info().Int("records", len(records)).Int("lemmas", len(lemmas)).Any("priority", priority).Msg("resolving variants of all lemmas")

	// resolve variants of every lemma as if it was searched exactly
	reached := make(map[lex.DictRecord]struct{}, len(records))
	shown := make(map[string]string, len(lemmas))
	var mu sync.Mutex
	jobs := make(chan string)
	errs := make(chan error, args.workers)
	var wg sync.WaitGroup
	var done int
	for w := 0; w < args.workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for lemma := range jobs {
				variants, err := actions.ResolveLexTerm(ctx, lemma)
				if err != nil {
					errs <- fmt.Errorf("failed to resolve %q: %w", lemma, err)
					return
				}
				refs := lex.ReachedRecords(variants)
				desc := fmtVariants(variants)
				mu.Lock()
				for _, ref := range refs {
					reached[ref] = struct{}{}
				}
				shown[lemma] = desc
				done++
				if done%10000 == 0 {
					log.Info().Int("done", done).Int("total", len(lemmas)).Msg("progress")
				}
				mu.Unlock()
			}
		}()
	}
feed:
	for _, lemma := range lemmas {
		select {
		case jobs <- lemma:
		case err := <-errs:
			close(jobs)
			wg.Wait()
			return err
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// collect unreachable records with the description of their conflict with the main source
	unreachable := make([]unreachableRecord, 0, 1000)
	for _, lemma := range lemmas {
		lemmaRecs := byLemma[lemma]
		var mainSource lex.Source
		for _, src := range priority {
			if slices.ContainsFunc(lemmaRecs, func(r lex.DictRecord) bool { return r.Source == src }) {
				mainSource = src
				break
			}
		}
		var mainKeys []lex.LexKey
		for _, r := range lemmaRecs {
			if r.Source == mainSource && !slices.Contains(mainKeys, r.Key) {
				mainKeys = append(mainKeys, r.Key)
			}
		}
		for _, rec := range lemmaRecs {
			if _, ok := reached[rec]; ok {
				continue
			}
			item := unreachableRecord{rec: rec, mainSource: mainSource, mainKeys: mainKeys, shown: shown[lemma]}
			if rec.Source == mainSource {
				item.diff = "main-source"
			} else {
				item.diff = closestDiff(rec.Key, mainKeys)
			}
			unreachable = append(unreachable, item)
		}
	}

	if err := os.MkdirAll(args.outDir, 0o755); err != nil {
		return err
	}
	detailPath := filepath.Join(args.outDir, "unreachable.tsv")
	if err := writeUnreachableDetail(detailPath, unreachable); err != nil {
		return err
	}
	patternsPath := filepath.Join(args.outDir, "unreachable-patterns.tsv")
	if err := writeUnreachablePatterns(patternsPath, unreachable); err != nil {
		return err
	}

	perSource := make(map[lex.Source][2]int)
	for _, lemma := range lemmas {
		for _, rec := range byLemma[lemma] {
			v := perSource[rec.Source]
			v[0]++
			perSource[rec.Source] = v
		}
	}
	for _, u := range unreachable {
		v := perSource[u.rec.Source]
		v[1]++
		perSource[u.rec.Source] = v
	}
	fmt.Printf("source\trecords\tunreachable\n")
	for _, src := range priority {
		v := perSource[src]
		fmt.Printf("%s\t%d\t%d\n", src, v[0], v[1])
	}
	fmt.Printf("\ndetail: %s\npatterns: %s\n", detailPath, patternsPath)
	return nil
}

func fmtKeys(keys []lex.LexKey) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmtKey(k)
	}
	slices.Sort(parts)
	return strings.Join(slices.Compact(parts), " | ")
}

func writeUnreachableDetail(path string, items []unreachableRecord) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "lemma\tsource\texternal_id\thomonym\tkey\tmain_source\tmain_source_keys\tdiff\tshown_variants")
	for _, u := range items {
		fmt.Fprintf(
			w, "%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n",
			u.rec.Key.Lemma, u.rec.Source, u.rec.ID, u.rec.Homonym, fmtKey(u.rec.Key),
			u.mainSource, fmtKeys(u.mainKeys), u.diff, u.shown,
		)
	}
	return w.Flush()
}

// writeUnreachablePatterns aggregates unreachable records by the pattern
// "source key <- main source keys", which is the candidate for a pairing rule
func writeUnreachablePatterns(path string, items []unreachableRecord) error {
	type pattern struct {
		source     lex.Source
		pos        string
		mainSource lex.Source
		mainPos    string
		diff       string
	}
	type stats struct {
		count    int
		examples []string
	}
	agg := make(map[pattern]*stats)
	for _, u := range items {
		mainPos := make([]string, 0, len(u.mainKeys))
		for _, k := range u.mainKeys {
			mainPos = append(mainPos, k.Pos)
		}
		slices.Sort(mainPos)
		p := pattern{u.rec.Source, u.rec.Key.Pos, u.mainSource, strings.Join(slices.Compact(mainPos), ","), u.diff}
		s, ok := agg[p]
		if !ok {
			s = &stats{}
			agg[p] = s
		}
		s.count++
		if len(s.examples) < 10 {
			s.examples = append(s.examples, fmt.Sprintf("%s (%s ← %s)", u.rec.Key.Lemma, fmtKey(u.rec.Key), fmtKeys(u.mainKeys)))
		}
	}
	keys := make([]pattern, 0, len(agg))
	for k := range agg {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b pattern) int {
		return cmp.Or(
			cmp.Compare(agg[b].count, agg[a].count),
			cmp.Compare(a.source, b.source),
			cmp.Compare(a.pos, b.pos),
			cmp.Compare(a.mainPos, b.mainPos),
		)
	})

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "count\tsource\tpos\tmain_source\tmain_pos\tdiff\texamples")
	for _, k := range keys {
		s := agg[k]
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", s.count, k.source, k.pos, k.mainSource, k.mainPos, k.diff, strings.Join(s.examples, "; "))
	}
	return w.Flush()
}
