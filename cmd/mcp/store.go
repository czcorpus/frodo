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
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"
)

const (
	// laTableSuffix is a suffix of tables created by vert-tagextract
	// (the prefix is a corpus name or a "grouped" name of parallel corpora,
	// e.g. `intercorp_v16ud` for `intercorp_v16ud_cs`, `intercorp_v16ud_en`,...)
	laTableSuffix = "_liveattrs_entry"

	// cardinalitySampleSize is the number of rows used to estimate
	// a column cardinality before we decide whether to load its values
	// to memory
	cardinalitySampleSize = 20000

	// maxLiveRows limits number of distinct values fetched
	// from database in the "live" (SQL LIKE) search mode
	maxLiveRows = 500

	indexBuildConcurrency = 3
)

var (
	ErrCorpusNotFound = errors.New("corpus not found")
	ErrAttrNotFound   = errors.New("attribute not found")
)

// auxiliary (non-text-type) columns created by vert-tagextract
var auxColumns = []string{"id", "poscount", "wordcount", "corpus_id", "item_id"}

// ---------------------------------

type tableInfo struct {
	Name     string // full table name
	Prefix   string // table name without the `_liveattrs_entry` suffix
	AttrCols []string
}

// ---------------------------------

type valueEntry struct {
	Value     string
	norm      string
	Records   int64
	Positions int64
}

type columnIndex struct {
	Column string

	// Live means that the column has too many distinct values to be
	// kept in memory, so it is searched via SQL
	Live bool

	// Cardinality is the number of distinct values (exact for in-memory columns,
	// estimated for live ones)
	Cardinality int64

	// Values is sorted by Positions (desc)
	Values []valueEntry
}

// corpusIndex contains all text type values of a single corpus
type corpusIndex struct {
	CorpusID string
	Table    tableInfo

	// Filter is a value of the `corpus_id` column used to select
	// rows of the corpus. Empty means no filter.
	Filter  string
	Columns []*columnIndex
	BuiltAt time.Time
}

func (ci *corpusIndex) whereClause() (string, []any) {
	if ci.Filter == "" {
		return "", []any{}
	}
	return "corpus_id = ?", []any{ci.Filter}
}

// findColumns returns columns matching a user-provided attribute specification.
// Supported forms: `doc.author`, `doc_author` and `author` (any structure).
// An empty spec returns all the columns.
func (ci *corpusIndex) findColumns(attrSpec string) ([]*columnIndex, error) {
	if attrSpec == "" {
		return ci.Columns, nil
	}
	spec := strings.ToLower(strings.TrimSpace(attrSpec))
	spec = strings.Replace(spec, ".", "_", 1)
	var ans []*columnIndex
	for _, c := range ci.Columns {
		if c.Column == spec {
			return []*columnIndex{c}, nil
		}
		_, a := splitStructAttr(c.Column)
		if a == spec {
			ans = append(ans, c)
		}
	}
	if len(ans) == 0 {
		avail := make([]string, len(ci.Columns))
		for i, c := range ci.Columns {
			avail[i] = colToAttr(c.Column)
		}
		return nil, fmt.Errorf(
			"%w: '%s' (available: %s)", ErrAttrNotFound, attrSpec, strings.Join(avail, ", "))
	}
	return ans, nil
}

// ---------------------------------

type buildTask struct {
	done chan struct{}
	idx  *corpusIndex
	err  error
}

// Store provides access to liveattrs tables and maintains
// in-memory indexes of their values.
type Store struct {
	db          *sql.DB
	dbName      string
	maxDistinct int
	indexTTL    time.Duration
	tablesTTL   time.Duration

	mu           sync.Mutex
	tables       map[string]tableInfo // key = prefix
	tablesLoaded time.Time
	indexes      map[string]*corpusIndex
	building     map[string]*buildTask

	// tableCorpora caches distinct `corpus_id` values of each table
	tableCorpora map[string]cachedCorpusIDs // key = table name

	// notes contains (optional) usage notes of corpora
	notes *notesCache
}

type cachedCorpusIDs struct {
	ids    []string
	loaded time.Time
}

func NewStore(conf *Conf) (*Store, error) {
	mconf := mysql.NewConfig()
	mconf.Net = "tcp"
	mconf.Addr = conf.DB.Host
	mconf.User = conf.DB.User
	mconf.Passwd = conf.DB.Password
	mconf.DBName = conf.DB.Name
	mconf.Params = map[string]string{"charset": "utf8mb4"}
	db, err := sql.Open("mysql", mconf.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	db.SetMaxOpenConns(conf.DB.MaxOpenConns)
	db.SetConnMaxLifetime(5 * time.Minute)
	return &Store{
		db:          db,
		dbName:      conf.DB.Name,
		maxDistinct: conf.MaxDistinctValues,
		indexTTL:    time.Duration(conf.IndexTTLSecs) * time.Second,
		tablesTTL:   time.Duration(conf.TablesTTLSecs) * time.Second,
		tables:      make(map[string]tableInfo),
		indexes:     make(map[string]*corpusIndex),
		building:    make(map[string]*buildTask),

		tableCorpora: make(map[string]cachedCorpusIDs),
	}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// loadTables discovers all the liveattrs tables and their text type columns
func (s *Store) loadTables(ctx context.Context) (map[string]tableInfo, error) {
	s.mu.Lock()
	if len(s.tables) > 0 && time.Since(s.tablesLoaded) < s.tablesTTL {
		ans := s.tables
		s.mu.Unlock()
		return ans, nil
	}
	s.mu.Unlock()

	rows, err := s.db.QueryContext(
		ctx,
		"SELECT TABLE_NAME, COLUMN_NAME FROM information_schema.COLUMNS "+
			"WHERE TABLE_SCHEMA = ? AND TABLE_NAME LIKE ? "+
			"AND DATA_TYPE IN ('text', 'mediumtext', 'longtext', 'tinytext', 'varchar', 'char') "+
			"ORDER BY TABLE_NAME, ORDINAL_POSITION",
		s.dbName, `%\_liveattrs\_entry`,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to discover liveattrs tables: %w", err)
	}
	defer rows.Close()
	tables := make(map[string]tableInfo)
	for rows.Next() {
		var tName, cName string
		if err := rows.Scan(&tName, &cName); err != nil {
			return nil, fmt.Errorf("failed to discover liveattrs tables: %w", err)
		}
		if slices.Contains(auxColumns, cName) {
			continue
		}
		prefix := strings.TrimSuffix(tName, laTableSuffix)
		t := tables[prefix]
		t.Name = tName
		t.Prefix = prefix
		t.AttrCols = append(t.AttrCols, cName)
		tables[prefix] = t
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to discover liveattrs tables: %w", err)
	}
	s.mu.Lock()
	s.tables = tables
	s.tablesLoaded = time.Now()
	s.mu.Unlock()
	return tables, nil
}

func (s *Store) corpusExistsInTable(ctx context.Context, table, corpusID string) (bool, error) {
	var v int
	err := s.db.QueryRowContext(
		ctx,
		fmt.Sprintf("SELECT 1 FROM `%s` WHERE corpus_id = ? LIMIT 1", table),
		corpusID,
	).Scan(&v)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to test corpus existence in %s: %w", table, err)
	}
	return true, nil
}

// resolveCorpus finds a table containing data of the corpus and determines
// whether rows have to be filtered by `corpus_id`.
// Rules (mirroring vert-tagextract's "grouped corpus name"):
//  1. an exact `<corpus>_liveattrs_entry` table
//  2. the longest `<prefix>_liveattrs_entry` such that corpus = <prefix>_* and
//     the table contains rows with `corpus_id = corpus` (parallel corpora)
func (s *Store) resolveCorpus(ctx context.Context, corpusID string) (tableInfo, string, error) {
	tables, err := s.loadTables(ctx)
	if err != nil {
		return tableInfo{}, "", err
	}
	if t, ok := tables[corpusID]; ok {
		exists, err := s.corpusExistsInTable(ctx, t.Name, corpusID)
		if err != nil {
			return tableInfo{}, "", err
		}
		if exists {
			return t, corpusID, nil
		}
		return t, "", nil
	}
	var candidates []tableInfo
	for prefix, t := range tables {
		if strings.HasPrefix(corpusID, prefix+"_") {
			candidates = append(candidates, t)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return len(candidates[i].Prefix) > len(candidates[j].Prefix)
	})
	for _, t := range candidates {
		exists, err := s.corpusExistsInTable(ctx, t.Name, corpusID)
		if err != nil {
			return tableInfo{}, "", err
		}
		if exists {
			return t, corpusID, nil
		}
	}
	return tableInfo{}, "", fmt.Errorf("%w: %s", ErrCorpusNotFound, corpusID)
}

// GetIndex returns an index for the corpus. In case it does not exist yet,
// it is built (which may take some time for large corpora). In case it
// is expired, the old version is returned while a new one is built
// in the background.
func (s *Store) GetIndex(ctx context.Context, corpusID string) (*corpusIndex, error) {
	corpusID = strings.ToLower(strings.TrimSpace(corpusID))
	s.mu.Lock()
	idx, ok := s.indexes[corpusID]
	if ok {
		if time.Since(idx.BuiltAt) > s.indexTTL {
			s.startBuildLocked(corpusID)
		}
		s.mu.Unlock()
		return idx, nil
	}
	task := s.startBuildLocked(corpusID)
	s.mu.Unlock()

	select {
	case <-task.done:
		return task.idx, task.err
	case <-ctx.Done():
		return nil, fmt.Errorf(
			"index for %s is still being built, please try again later: %w", corpusID, ctx.Err())
	}
}

func (s *Store) startBuildLocked(corpusID string) *buildTask {
	if t, ok := s.building[corpusID]; ok {
		return t
	}
	task := &buildTask{done: make(chan struct{})}
	s.building[corpusID] = task
	go func() {
		t0 := time.Now()
		// the build is intentionally detached from any request context
		// so it can finish and be cached even if the caller gives up
		idx, err := s.buildIndex(context.Background(), corpusID)
		s.mu.Lock()
		if err == nil {
			s.indexes[corpusID] = idx
		}
		delete(s.building, corpusID)
		s.mu.Unlock()
		task.idx, task.err = idx, err
		close(task.done)
		if err != nil {
			log.Error().Err(err).Str("corpus", corpusID).Msg("failed to build text types index")

		} else {
			log.Info().
				Str("corpus", corpusID).
				Str("table", idx.Table.Name).
				Float64("procTimeSecs", time.Since(t0).Seconds()).
				Msg("text types index built")
		}
	}()
	return task
}

func (s *Store) buildIndex(ctx context.Context, corpusID string) (*corpusIndex, error) {
	table, filter, err := s.resolveCorpus(ctx, corpusID)
	if err != nil {
		return nil, err
	}
	idx := &corpusIndex{
		CorpusID: corpusID,
		Table:    table,
		Filter:   filter,
		Columns:  make([]*columnIndex, len(table.AttrCols)),
		BuiltAt:  time.Now(),
	}
	where, args := idx.whereClause()
	if where != "" {
		where = " AND " + where
	}

	var totalRows int64
	if err := s.db.QueryRowContext(
		ctx,
		fmt.Sprintf("SELECT COUNT(*) FROM `%s` WHERE 1 = 1 %s", table.Name, where),
		args...,
	).Scan(&totalRows); err != nil {
		return nil, fmt.Errorf("failed to count rows of %s: %w", table.Name, err)
	}

	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(indexBuildConcurrency)
	for i, col := range table.AttrCols {
		grp.Go(func() error {
			ci, err := s.buildColumnIndex(gctx, table.Name, col, where, args, totalRows)
			if err != nil {
				return err
			}
			idx.Columns[i] = ci
			return nil
		})
	}
	if err := grp.Wait(); err != nil {
		return nil, err
	}
	return idx, nil
}

func (s *Store) buildColumnIndex(
	ctx context.Context,
	table, col, where string,
	args []any,
	totalRows int64,
) (*columnIndex, error) {
	ans := &columnIndex{Column: col}

	// 1) cheap cardinality estimation based on a sample
	if totalRows > cardinalitySampleSize {
		var sampleDistinct, sampleNonNull int64
		if err := s.db.QueryRowContext(
			ctx,
			fmt.Sprintf(
				"SELECT COUNT(DISTINCT v), COUNT(v) FROM "+
					"(SELECT `%s` AS v FROM `%s` WHERE 1 = 1 %s LIMIT %d) AS x",
				col, table, where, cardinalitySampleSize,
			),
			args...,
		).Scan(&sampleDistinct, &sampleNonNull); err != nil {
			return nil, fmt.Errorf("failed to estimate cardinality of %s.%s: %w", table, col, err)
		}
		if sampleNonNull > 0 {
			estimated := int64(float64(sampleDistinct) / float64(cardinalitySampleSize) * float64(totalRows))
			if estimated > int64(s.maxDistinct) {
				ans.Live = true
				ans.Cardinality = estimated
				log.Debug().
					Str("table", table).
					Str("column", col).
					Int64("estimatedCardinality", estimated).
					Msg("column will be searched live")
				return ans, nil
			}
		}
	}

	// 2) load distinct values
	rows, err := s.db.QueryContext(
		ctx,
		fmt.Sprintf(
			"SELECT `%s`, COUNT(*), COALESCE(SUM(poscount), 0) FROM `%s` "+
				"WHERE `%s` IS NOT NULL AND `%s` <> '' %s GROUP BY `%s` LIMIT %d",
			col, table, col, col, where, col, s.maxDistinct+1,
		),
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to load values of %s.%s: %w", table, col, err)
	}
	defer rows.Close()
	for rows.Next() {
		var e valueEntry
		if err := rows.Scan(&e.Value, &e.Records, &e.Positions); err != nil {
			return nil, fmt.Errorf("failed to load values of %s.%s: %w", table, col, err)
		}
		e.norm = normalize(e.Value)
		ans.Values = append(ans.Values, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to load values of %s.%s: %w", table, col, err)
	}
	if len(ans.Values) > s.maxDistinct {
		ans.Live = true
		ans.Cardinality = int64(len(ans.Values))
		ans.Values = nil
		return ans, nil
	}
	ans.Cardinality = int64(len(ans.Values))
	sort.SliceStable(ans.Values, func(i, j int) bool {
		return ans.Values[i].Positions > ans.Values[j].Positions
	})
	return ans, nil
}

// liveSearch searches a high-cardinality column directly in the database.
// Each query token must be contained in the value. The table collation
// (utf8mb4_general_ci) makes the comparison case and (mostly) diacritics insensitive.
func (s *Store) liveSearch(
	ctx context.Context,
	idx *corpusIndex,
	col string,
	q searchQuery,
) ([]valueEntry, bool, error) {
	conds := make([]string, 0, len(q.tokens)+1)
	args := make([]any, 0, len(q.tokens)+1)
	for _, t := range q.tokens {
		conds = append(conds, fmt.Sprintf("`%s` LIKE ?", col))
		args = append(args, "%"+escapeLike(t)+"%")
	}
	if w, wArgs := idx.whereClause(); w != "" {
		conds = append(conds, w)
		args = append(args, wArgs...)
	}
	rows, err := s.db.QueryContext(
		ctx,
		fmt.Sprintf(
			"SELECT `%s`, COUNT(*), COALESCE(SUM(poscount), 0) FROM `%s` WHERE %s GROUP BY `%s` LIMIT %d",
			col, idx.Table.Name, strings.Join(conds, " AND "), col, maxLiveRows+1,
		),
		args...,
	)
	if err != nil {
		return nil, false, fmt.Errorf("failed to search %s.%s: %w", idx.Table.Name, col, err)
	}
	defer rows.Close()
	var ans []valueEntry
	for rows.Next() {
		var e valueEntry
		if err := rows.Scan(&e.Value, &e.Records, &e.Positions); err != nil {
			return nil, false, fmt.Errorf("failed to search %s.%s: %w", idx.Table.Name, col, err)
		}
		e.norm = normalize(e.Value)
		ans = append(ans, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("failed to search %s.%s: %w", idx.Table.Name, col, err)
	}
	truncated := len(ans) > maxLiveRows
	if truncated {
		ans = ans[:maxLiveRows]
	}
	return ans, truncated, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// WarmCorpusIDs loads corpus IDs of all tables so the first
// ListCorpora call is fast.
func (s *Store) WarmCorpusIDs(ctx context.Context) error {
	t0 := time.Now()
	if _, _, err := s.ListCorpora(ctx, "", 0); err != nil {
		return err
	}
	log.Info().Float64("procTimeSecs", time.Since(t0).Seconds()).Msg("corpus IDs of liveattrs tables loaded")
	return nil
}

// tableCorpusIDs returns (cached) distinct corpus IDs stored in a table
func (s *Store) tableCorpusIDs(ctx context.Context, table string) ([]string, error) {
	s.mu.Lock()
	c, ok := s.tableCorpora[table]
	s.mu.Unlock()
	// corpus IDs within existing tables change rarely (and new tables are
	// detected via tablesTTL), so we can use the longer index TTL here
	if ok && time.Since(c.loaded) < s.indexTTL {
		return c.ids, nil
	}
	rows, err := s.db.QueryContext(
		ctx, fmt.Sprintf("SELECT DISTINCT corpus_id FROM `%s`", table))
	if err != nil {
		return nil, fmt.Errorf("failed to list corpora in %s: %w", table, err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id sql.NullString
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to list corpora in %s: %w", table, err)
		}
		if id.Valid && id.String != "" {
			ids = append(ids, id.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to list corpora in %s: %w", table, err)
	}
	sort.Strings(ids)
	s.mu.Lock()
	s.tableCorpora[table] = cachedCorpusIDs{ids: ids, loaded: time.Now()}
	s.mu.Unlock()
	return ids, nil
}

// ListCorpora lists corpora (found in liveattrs tables) whose ID contains
// the nameQuery (case insensitive). Only matching corpus IDs are listed
// for tables shared by multiple (parallel) corpora. At most maxItems tables
// are returned, the second returned value is the total number of matching tables.
func (s *Store) ListCorpora(ctx context.Context, nameQuery string, maxItems int) ([]corpusListItem, int, error) {
	tables, err := s.loadTables(ctx)
	if err != nil {
		return nil, 0, err
	}
	nameQuery = strings.ToLower(nameQuery)
	sorted := make([]tableInfo, 0, len(tables))
	for _, t := range tables {
		sorted = append(sorted, t)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	results := make([]*corpusListItem, len(sorted))
	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(indexBuildConcurrency)
	for i, t := range sorted {
		grp.Go(func() error {
			ids, err := s.tableCorpusIDs(gctx, t.Name)
			if err != nil {
				return err
			}
			var matching []string
			for _, id := range ids {
				if strings.Contains(strings.ToLower(id), nameQuery) {
					matching = append(matching, id)
				}
			}
			if len(matching) == 0 {
				return nil
			}
			attrs := make([]string, len(t.AttrCols))
			for j, c := range t.AttrCols {
				attrs[j] = colToAttr(c)
			}
			results[i] = &corpusListItem{Table: t.Name, CorpusIDs: matching, Attrs: attrs}
			return nil
		})
	}
	if err := grp.Wait(); err != nil {
		return nil, 0, err
	}
	ans := make([]corpusListItem, 0, maxItems)
	var total int
	for _, r := range results {
		if r == nil {
			continue
		}
		total++
		if len(ans) < maxItems {
			ans = append(ans, *r)
		}
	}
	return ans, total, nil
}

type corpusListItem struct {
	Table     string   `json:"table"`
	CorpusIDs []string `json:"corpusIds"`
	Attrs     []string `json:"attrs"`
}
