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
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/rs/zerolog/log"
)

// mysqlErrNoSuchTable is a MySQL/MariaDB error code for a missing table
const mysqlErrNoSuchTable = 1146

// corpusNotes contains usage notes (for LLMs) of a single corpus, see notes-schema.sql.
// Within each level, notes of linked conventions go first, followed by
// corpus-specific notes.
type corpusNotes struct {
	Corpus  []string
	Structs map[string][]string // key = structure name
	Attrs   map[string][]string // key = db column name (e.g. `doc_author`)
}

func (cn *corpusNotes) add(structName, attr, note string) {
	switch {
	case structName == "":
		cn.Corpus = append(cn.Corpus, note)
	case attr == "":
		if cn.Structs == nil {
			cn.Structs = make(map[string][]string)
		}
		cn.Structs[structName] = append(cn.Structs[structName], note)
	default:
		if cn.Attrs == nil {
			cn.Attrs = make(map[string][]string)
		}
		col := structName + "_" + attr
		cn.Attrs[col] = append(cn.Attrs[col], note)
	}
}

// usageNotes is a JSON representation of notes relevant for a tool response
type usageNotes struct {
	Corpus     []string            `json:"corpus,omitempty"`
	Structures map[string][]string `json:"structures,omitempty"`
	Attributes map[string][]string `json:"attributes,omitempty"`
}

func (un *usageNotes) isEmpty() bool {
	return len(un.Corpus) == 0 && len(un.Structures) == 0 && len(un.Attributes) == 0
}

// view selects notes relevant for the provided columns (structure notes
// are included for structures of the columns). Notes of structures
// and attributes not present in cols are omitted. With includeAttrs set
// to false, attribute notes are omitted (e.g. because they are reported
// along with the attributes). Returns nil if there is nothing to report.
func (cn *corpusNotes) view(cols []string, includeAttrs bool) *usageNotes {
	if cn == nil {
		return nil
	}
	ans := &usageNotes{Corpus: cn.Corpus}
	for _, col := range cols {
		s, _ := splitStructAttr(col)
		if notes, ok := cn.Structs[s]; ok && s != "" {
			if ans.Structures == nil {
				ans.Structures = make(map[string][]string)
			}
			ans.Structures[s] = notes
		}
		if notes, ok := cn.Attrs[col]; ok && includeAttrs {
			if ans.Attributes == nil {
				ans.Attributes = make(map[string][]string)
			}
			ans.Attributes[colToAttr(col)] = notes
		}
	}
	if ans.isEmpty() {
		return nil
	}
	return ans
}

// ---------------------------------

// notesCache holds notes of all corpora (the tables are expected to be small)
type notesCache struct {
	data     map[string]*corpusNotes // key = lowercase corpus ID
	loaded   time.Time
	notFound bool // the tables do not exist
}

func normNoteKey(v sql.NullString) string {
	if !v.Valid {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(v.String))
}

// loadNotes loads notes of all corpora. Missing tables are not considered
// an error (the feature is optional) - an empty map is returned.
func (s *Store) loadNotes(ctx context.Context) (map[string]*corpusNotes, bool, error) {
	rows, err := s.db.QueryContext(
		ctx,
		"SELECT corpus_id, `struct`, attr, note FROM ("+
			"SELECT cc.corpus_id, n.`struct`, n.attr, n.note, 0 AS src, cc.convention_id, n.id "+
			"FROM mcp_corpus_convention AS cc "+
			"JOIN mcp_convention_note AS n ON n.convention_id = cc.convention_id "+
			"UNION ALL "+
			"SELECT corpus_id, `struct`, attr, note, 1 AS src, 0, id FROM mcp_corpus_note"+
			") AS x ORDER BY corpus_id, src, convention_id, id",
	)
	if err != nil {
		var myErr *mysql.MySQLError
		if errors.As(err, &myErr) && myErr.Number == mysqlErrNoSuchTable {
			return map[string]*corpusNotes{}, true, nil
		}
		return nil, false, fmt.Errorf("failed to load corpus notes: %w", err)
	}
	defer rows.Close()
	ans := make(map[string]*corpusNotes)
	for rows.Next() {
		var corpusID string
		var structName, attr sql.NullString
		var note string
		if err := rows.Scan(&corpusID, &structName, &attr, &note); err != nil {
			return nil, false, fmt.Errorf("failed to load corpus notes: %w", err)
		}
		note = strings.TrimSpace(note)
		if note == "" {
			continue
		}
		sName, aName := normNoteKey(structName), normNoteKey(attr)
		if sName == "" && aName != "" {
			log.Warn().
				Str("corpus", corpusID).
				Str("attr", aName).
				Msg("ignoring corpus note with an attribute but without a structure")
			continue
		}
		key := strings.ToLower(strings.TrimSpace(corpusID))
		cn, ok := ans[key]
		if !ok {
			cn = &corpusNotes{}
			ans[key] = cn
		}
		cn.add(sName, aName, note)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("failed to load corpus notes: %w", err)
	}
	return ans, false, nil
}

// CorpusNotes returns usage notes of a corpus (nil if there are none).
// The notes are optional, so errors are only logged.
// Notes are reloaded after tablesTTL.
func (s *Store) CorpusNotes(ctx context.Context, corpusID string) *corpusNotes {
	s.mu.Lock()
	cache := s.notes
	s.mu.Unlock()
	if cache == nil || time.Since(cache.loaded) >= s.tablesTTL {
		data, notFound, err := s.loadNotes(ctx)
		if err != nil {
			log.Error().Err(err).Msg("failed to load corpus notes")
			if cache == nil {
				return nil
			}
			// keep using the old version

		} else {
			if notFound && (cache == nil || !cache.notFound) {
				log.Info().Msg("corpus notes tables not found - no notes will be provided")
			}
			cache = &notesCache{data: data, loaded: time.Now(), notFound: notFound}
			s.mu.Lock()
			s.notes = cache
			s.mu.Unlock()
		}
	}
	return cache.data[strings.ToLower(strings.TrimSpace(corpusID))]
}
