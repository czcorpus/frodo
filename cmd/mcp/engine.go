// Copyright 2026 Tomas Machalek <tomas.machalek@gmail.com>
// Copyright 2026 Charles University, Faculty of Arts,
//                Institute of the Czech National Corpus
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
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
)

type searchHit struct {
	Attr      string `json:"attr"`
	Value     string `json:"value"`
	Match     string `json:"match,omitempty"`
	Records   int64  `json:"records"`
	Positions int64  `json:"positions"`
	CQL       string `json:"cql"`

	score matchKind
	isID  bool
	col   string
}

type searchResult struct {
	Corpus       string      `json:"corpus"`
	Table        string      `json:"table"`
	Query        string      `json:"query,omitempty"`
	Attr         string      `json:"attr,omitempty"`
	TotalMatches int         `json:"totalMatches"`
	Truncated    bool        `json:"truncated"`
	Hits         []searchHit `json:"hits"`
	Notes        []string    `json:"notes,omitempty"`

	// UsageNotes describe how the corpus (and its structures
	// and attributes found in hits) should be used in queries
	UsageNotes *usageNotes `json:"usageNotes,omitempty"`
}

type attrInfo struct {
	Attr        string   `json:"attr"`
	Cardinality int64    `json:"cardinality"`
	Estimated   bool     `json:"cardinalityEstimated,omitempty"`
	TopValues   []string `json:"topValues,omitempty"`

	// UsageNotes describe how the attribute should be used in queries
	UsageNotes []string `json:"usageNotes,omitempty"`
}

type attrsResult struct {
	Corpus string `json:"corpus"`
	Table  string `json:"table"`

	// UsageNotes contain corpus and structure level notes
	// (attribute notes are attached to individual attributes)
	UsageNotes *usageNotes `json:"usageNotes,omitempty"`
	Attrs      []attrInfo  `json:"attrs"`
}

type Engine struct {
	store *Store
}

// isIDAttr tests whether a column looks like an identifier (e.g. `doc_id`, `text_id`).
// Such values often contain author names/titles in a mangled form
// (`cs:rowling-princ:00`), so they should not outrank "real" values.
func isIDAttr(col string) bool {
	_, a := splitStructAttr(col)
	return a == "id" || strings.HasSuffix(a, "_id") || strings.HasPrefix(a, "id_")
}

func newHit(col string, e valueEntry, m matchKind) searchHit {
	score := m
	if isIDAttr(col) && m > matchFuzzy && m < matchExact {
		score--
	}
	return searchHit{
		Attr:      colToAttr(col),
		Value:     e.Value,
		Match:     m.String(),
		Records:   e.Records,
		Positions: e.Positions,
		CQL:       cqlWithin(col, e.Value),
		score:     score,
		isID:      isIDAttr(col),
		col:       col,
	}
}

// lessHit defines ordering of search results: match quality (with ID attributes
// demoted), then "real" attributes before ID ones, then frequency.
func lessHit(a, b searchHit) bool {
	if a.score != b.score {
		return a.score > b.score
	}
	if a.isID != b.isID {
		return !a.isID
	}
	return a.Positions > b.Positions
}

// Search searches for text type values matching the query.
// If the query is empty, the most frequent values of the attribute(s) are returned.
func (eng *Engine) Search(
	ctx context.Context,
	corpusID, query, attr string,
	limit int,
) (*searchResult, error) {
	idx, err := eng.store.GetIndex(ctx, corpusID)
	if err != nil {
		return nil, err
	}
	cols, err := idx.findColumns(attr)
	if err != nil {
		return nil, err
	}
	q := newSearchQuery(query)
	ans := &searchResult{
		Corpus: idx.CorpusID,
		Table:  idx.Table.Name,
		Query:  query,
		Attr:   attr,
		Hits:   []searchHit{},
	}

	if q.isEmpty() {
		if attr == "" {
			return nil, fmt.Errorf("either query or attr must be specified")
		}
		for _, c := range cols {
			if c.Live {
				ans.Notes = append(
					ans.Notes,
					fmt.Sprintf(
						"attribute %s has too many values (~%d) to be listed - please provide a query",
						colToAttr(c.Column), c.Cardinality),
				)
				continue
			}
			ans.TotalMatches += len(c.Values)
			for _, v := range c.Values {
				ans.Hits = append(ans.Hits, newHit(c.Column, v, matchNone))
			}
		}
		sort.SliceStable(ans.Hits, func(i, j int) bool {
			return ans.Hits[i].Positions > ans.Hits[j].Positions
		})
		for i := range ans.Hits {
			ans.Hits[i].Match = ""
		}
		if len(ans.Hits) > limit {
			ans.Hits = ans.Hits[:limit]
			ans.Truncated = true
		}
		eng.attachSearchNotes(ctx, idx, ans, cols, attr)
		return ans, nil
	}

	var hits []searchHit
	var liveCols []string
	for _, c := range cols {
		if c.Live {
			vals, truncated, err := eng.store.liveSearch(ctx, idx, c.Column, q)
			if err != nil {
				return nil, err
			}
			for _, v := range vals {
				if m := q.matchValue(v.norm, false); m > matchNone {
					hits = append(hits, newHit(c.Column, v, m))

				} else {
					// DB collation matched something our normalization does not
					// (or vice versa) - trust the database
					hits = append(hits, newHit(c.Column, v, matchSubstring))
				}
			}
			if truncated {
				ans.Truncated = true
			}
			liveCols = append(liveCols, colToAttr(c.Column))
			continue
		}
		for _, v := range c.Values {
			if m := q.matchValue(v.norm, false); m > matchNone {
				hits = append(hits, newHit(c.Column, v, m))
			}
		}
	}

	// fuzzy matching is used only as a fallback as it is both slower
	// and produces more noise
	if len(hits) < limit {
		for _, c := range cols {
			if c.Live {
				continue
			}
			for _, v := range c.Values {
				if q.matchValue(v.norm, false) > matchNone {
					continue // already included
				}
				if m := q.matchValue(v.norm, true); m == matchFuzzy {
					hits = append(hits, newHit(c.Column, v, m))
				}
			}
		}
	}
	if len(liveCols) > 0 {
		ans.Notes = append(
			ans.Notes,
			fmt.Sprintf("high-cardinality attributes searched without fuzzy matching: %v", liveCols),
		)
	}

	sort.SliceStable(hits, func(i, j int) bool { return lessHit(hits[i], hits[j]) })
	ans.TotalMatches = len(hits)
	if len(hits) > limit {
		hits = hits[:limit]
		ans.Truncated = true
	}
	if len(hits) > 0 {
		ans.Hits = hits
	}
	eng.attachSearchNotes(ctx, idx, ans, cols, attr)
	return ans, nil
}

// attachSearchNotes adds usage notes relevant for the search result - i.e. corpus
// notes and notes of attributes (and their structures) found in hits. If the search
// was restricted to an attribute, its notes are included even if there are no hits.
func (eng *Engine) attachSearchNotes(
	ctx context.Context,
	idx *corpusIndex,
	ans *searchResult,
	searchedCols []*columnIndex,
	attr string,
) {
	notes := eng.store.CorpusNotes(ctx, idx.CorpusID)
	if notes == nil {
		return
	}
	var cols []string
	if attr != "" {
		for _, c := range searchedCols {
			cols = append(cols, c.Column)
		}
	}
	for _, h := range ans.Hits {
		if !slices.Contains(cols, h.col) {
			cols = append(cols, h.col)
		}
	}
	ans.UsageNotes = notes.view(cols, true)
}

// Attributes lists all text type attributes of a corpus with their
// cardinality and a few most frequent values.
func (eng *Engine) Attributes(ctx context.Context, corpusID string, numTopValues int) (*attrsResult, error) {
	idx, err := eng.store.GetIndex(ctx, corpusID)
	if err != nil {
		return nil, err
	}
	ans := &attrsResult{
		Corpus: idx.CorpusID,
		Table:  idx.Table.Name,
		Attrs:  make([]attrInfo, len(idx.Columns)),
	}
	notes := eng.store.CorpusNotes(ctx, idx.CorpusID)
	cols := make([]string, len(idx.Columns))
	for i, c := range idx.Columns {
		cols[i] = c.Column
	}
	ans.UsageNotes = notes.view(cols, false)
	for i, c := range idx.Columns {
		item := attrInfo{
			Attr:        colToAttr(c.Column),
			Cardinality: c.Cardinality,
			Estimated:   c.Live,
		}
		for j := 0; j < numTopValues && j < len(c.Values); j++ {
			item.TopValues = append(item.TopValues, c.Values[j].Value)
		}
		if notes != nil {
			item.UsageNotes = notes.Attrs[c.Column]
		}
		ans.Attrs[i] = item
	}
	return ans, nil
}
