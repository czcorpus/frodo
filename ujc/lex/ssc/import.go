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

package ssc

import (
	"bufio"
	"context"
	"fmt"
	"frodo/ujc/lex"
	"os"
	"strconv"
	"strings"

	"github.com/czcorpus/cnc-gokit/util"
)

const (
	procChunkSize = 5
)

type SrcFileRow struct {
	ParentID    string
	EntryID     string
	Type        string
	SortOrder   string
	Variant     string
	LemmaType   string
	Homonymy    string
	Pos         string
	Gender      string
	Aspect      string
	Uninflected string
	Plurality   string
	Changed     string
}

type importDataChunk struct {
	Items    []SrcFileRow
	Error    error
	NotFatal bool
}

// expandParentheses expands optional parts of a lemma written in parentheses,
// e.g. "blondýn(k)a" -> ["blondýna", "blondýnka"]. Multiple optional parts
// produce all combinations. Whitespace of the expanded lemmas is normalized,
// so omitted optional words leave no extra spaces, e.g. "hýbat (se)" -> ["hýbat", "hýbat se"].
// Lemmas without parentheses are returned unchanged.
func expandParentheses(value string) ([]string, error) {
	if !strings.ContainsAny(value, "()") {
		return []string{value}, nil
	}
	ans, err := expandParts(value)
	if err != nil {
		return nil, err
	}
	for i, v := range ans {
		ans[i] = strings.Join(strings.Fields(v), " ")
	}
	return ans, nil
}

// expandParts expands parentheses of the value recursively, see expandParentheses
func expandParts(value string) ([]string, error) {
	start := strings.IndexRune(value, '(')
	end := strings.IndexRune(value, ')')
	if start == -1 && end == -1 {
		return []string{value}, nil
	}
	if start == -1 || end == -1 || end < start {
		return nil, fmt.Errorf("unbalanced parentheses in %q", value)
	}
	optional := value[start+1 : end]
	if strings.ContainsRune(optional, '(') {
		return nil, fmt.Errorf("nested parentheses in %q", value)
	}
	rest, err := expandParts(value[end+1:])
	if err != nil {
		return nil, err
	}
	prefix := value[:start]
	ans := make([]string, 0, 2*len(rest))
	for _, r := range rest {
		ans = append(ans, prefix+r)
	}
	for _, r := range rest {
		ans = append(ans, prefix+optional+r)
	}
	return ans, nil
}

// stripMarkers removes leading and trailing marker characters
// '~' and '*' from a lemma, e.g. "~ový" -> "ový", "pes*" -> "pes".
func stripMarkers(value string) string {
	return strings.Trim(value, "~*")
}

// ReadTSV reads SSC source data. If strip is true, leading/trailing markers
// '~' and '*' are removed from variants. If expand is true, variants containing
// optional parts in parentheses (e.g. "blondýn(k)a") are replaced
// by all their expanded forms, each with the same values of other columns.
func ReadTSV(ctx context.Context, path string, strip, expand bool) (<-chan importDataChunk, error) {
	ans := make(chan importDataChunk, 50)
	go func() {
		defer close(ans)
		f, err := os.Open(path)
		if err != nil {
			ans <- importDataChunk{Error: fmt.Errorf("failed to open TSV file: %w", err)}
			return
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)

		scanner.Scan() // first line is header
		lineNum := 1

		chunk := make([]SrcFileRow, 0, procChunkSize)
		for scanner.Scan() {
			lineNum++
			line := scanner.Text()
			if line == "" {
				continue
			}
			fields := strings.Split(line, "\t")
			if len(fields) != 13 {
				ans <- importDataChunk{Error: fmt.Errorf("line %d: expected 13 fields, got %d", lineNum, len(fields))}
				return
			}
			pluralityIndexMap := map[string]int{"": lex.PluralityNone, "plurale_tantum": lex.PluralityOnly}
			plurality, ok := pluralityIndexMap[fields[11]]
			if !ok {
				ans <- importDataChunk{Error: fmt.Errorf("unknown plurality value: %s", fields[11])}
			}
			row := SrcFileRow{
				ParentID:    fields[0],
				EntryID:     fields[1],
				Type:        fields[2],
				SortOrder:   util.Ternary(fields[3] == "", "1", fields[3]),
				Variant:     fields[4],
				LemmaType:   fields[5],
				Homonymy:    util.Ternary(fields[6] == "", "0", fields[6]),
				Pos:         fields[7],
				Gender:      util.Ternary(fields[8] == "M", "U", fields[8]),
				Aspect:      fields[9],
				Uninflected: util.Ternary(fields[10] == "", "0", "1"),
				Plurality:   strconv.Itoa(plurality),
				Changed:     fields[12],
			}
			if row.Pos == "" {
				row.Pos = lex.PosUnkn
				ans <- importDataChunk{Error: fmt.Errorf("line %d: empty pos, using '%s'", lineNum, lex.PosUnkn), NotFatal: true}
			}

			if strip {
				if stripped := stripMarkers(row.Variant); stripped != row.Variant {
					ans <- importDataChunk{Error: fmt.Errorf("line %d: stripped markers %q -> %q", lineNum, row.Variant, stripped), NotFatal: true}
					row.Variant = stripped
				}
			}

			variants := []string{row.Variant}
			if expand {
				variants, err = expandParentheses(row.Variant)
				if err != nil {
					ans <- importDataChunk{Error: fmt.Errorf("line %d: %w", lineNum, err)}
					return
				}
				if len(variants) > 1 {
					ans <- importDataChunk{Error: fmt.Errorf("line %d: expanded %q to %d variants", lineNum, row.Variant, len(variants)), NotFatal: true}
				}
			}
			for _, v := range variants {
				expRow := row
				expRow.Variant = v
				chunk = append(chunk, expRow)
			}

			if len(chunk) >= procChunkSize {
				select {
				case <-ctx.Done():
					return
				default:
				}

				ans <- importDataChunk{Items: chunk}
				chunk = make([]SrcFileRow, 0, procChunkSize)
			}
		}
		if err := scanner.Err(); err != nil {
			ans <- importDataChunk{Error: fmt.Errorf("failed to read TSV file: %w", err)}
		}
		if len(chunk) > 0 {
			ans <- importDataChunk{Items: chunk}
		}
	}()

	return ans, nil
}
