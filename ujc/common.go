// Copyright 2026 Tomas Machalek <tomas.machalek@gmail.com>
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

package ujc

import (
	"frodo/ujc/lex"

	"github.com/czcorpus/mquery-common/corp"
)

type Conf struct {
	BoundDict      string       `json:"boundDict"`
	SourcePriority []lex.Source `json:"sourcePriority"`

	// CQLCorpora are additional corpora (besides the searched one)
	// to create CQL queries for in lex dictionary search
	CQLCorpora []string `json:"cqlCorpora"`

	// CQLCorpusAliases maps corpora to corpora with the same CQL
	// (e.g. a corpus without dictionary), the CQL of the target corpus
	// is copied, so the target must be searched or listed in CQLCorpora
	CQLCorpusAliases map[string]string `json:"cqlCorpusAliases"`

	// CQLTagsets maps corpora to their tagsets, tag values depending
	// on the tagset (e.g. verb aspect) are searched only in corpora
	// with a known tagset, cs_cnc2020 is used for corpora not listed here
	CQLTagsets map[string]corp.SupportedTagset `json:"cqlTagsets"`
}
