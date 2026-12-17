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
	"errors"
	"frodo/corpus"
	"frodo/db/mysql"
	"frodo/dictionary"
	dictActions "frodo/dictionary/actions"
	"net/http"
	"sync"

	"github.com/czcorpus/cnc-gokit/uniresp"
	"github.com/czcorpus/mquery-common/corp"
	"github.com/gin-gonic/gin"
)

type LexDictResponse struct {
	Matches     []dictionary.Lemma `json:"matches"`
	Suggestions []string           `json:"suggestions"`
}

type LexExtraData struct {
	CorpusId string            `json:"corpusId"`
	Variant  LexItem           `json:"variant"`
	CQL      map[string]string `json:"cql,omitempty"`

	// Trace describes how CQL was created, it is returned on request only
	Trace *CQLTrace `json:"trace,omitempty"`
}

// removeCQLTraces removes traces of CQL creation from extra data of the matches
func removeCQLTraces(matches []dictionary.Lemma) {
	for i := range matches {
		if extra, ok := matches[i].ExtraData.(LexExtraData); ok {
			extra.Trace = nil
			matches[i].ExtraData = extra
		}
	}
}

type Actions struct {
	db          *mysql.Adapter
	dictActions *dictActions.Actions
	corpConf    *corpus.CorporaSetup

	// sourcePriority defines the order of lexicon sources to be used for variants
	sourcePriority []Source

	// frodo will try to provide CQL for these corpora
	cqlCorpora []string

	// cqlCorpusAliases maps corpora to corpora with the same CQL
	cqlCorpusAliases map[string]string

	// cqlTagsets maps corpora to their tagsets
	cqlTagsets map[string]corp.SupportedTagset

	// corpusFeatures caches corpusFeatures by corpus ID
	corpusFeatures sync.Map
}

// SearchWord godoc
// @Summary      Search a term in the lexicon and corresponding corpus
// @Description  Searches the term (including its "se"/"si" variants) in the lexicon sources,
// @Description  resolves all variants of the found entry (including variants of proxy lemmas
// @Description  of archaic entries) and joins them with corpus data
// @Description  (frequencies, forms, sublemmas). Corpus-only sublemma variants of the found
// @Description  lemmas are appended only if explicitly searched (the term is their sublemma or form).
// @Description  Additional lexicon candidates and typo corrections are returned as suggestions.
// @Produce      json
// @Param        corpusId path string true "Used corpus"
// @Param        term path string true "Searched term"
// @Param        trace query string false "Set to 1 to describe how CQL of each match was created (extraData.trace)"
// @Success      200 {object} LexDictResponse{matches=[]dictionary.Lemma{extraData=LexExtraData}}
// @Failure      400 {object} uniresp.ActionError
// @Failure      500 {object} uniresp.ActionError
// @Router       /dictionary/lex/{corpusId}/search/{term} [get]
func (actions *Actions) SearchWord(ctx *gin.Context) {
	resp, err := actions.search(ctx, ctx.Param("corpusId"), ctx.Param("term"))
	if errors.Is(err, ErrInvalidCorpusName) {
		uniresp.RespondWithErrorJSON(ctx, err, http.StatusBadRequest)
		return
	}
	if err != nil {
		uniresp.RespondWithErrorJSON(ctx, err, http.StatusInternalServerError)
		return
	}
	if ctx.Query("trace") != "1" {
		removeCQLTraces(resp.Matches)
	}
	uniresp.WriteJSONResponse(ctx.Writer, resp)
}

// Sample godoc
// @Summary      Returns random list of example words
// @Produce      json
// @Success      200 {object} []string
// @Failure      500 {object} uniresp.ActionError
// @Router       /dictionary/lex/sample [get]
func (actions *Actions) Sample(ctx *gin.Context) {
	words, err := GetRandomUniqueWords(ctx, actions.db.DB())
	if err != nil {
		uniresp.RespondWithErrorJSON(ctx, err, http.StatusInternalServerError)
		return
	}
	uniresp.WriteJSONResponse(ctx.Writer, words)
}

func NewActions(
	db *mysql.Adapter,
	dictActions *dictActions.Actions,
	corpConf *corpus.CorporaSetup,
	sourcePriority []Source,
	cqlCorpora []string,
	cqlCorpusAliases map[string]string,
	cqlTagsets map[string]corp.SupportedTagset,
) *Actions {
	return &Actions{
		db:               db,
		dictActions:      dictActions,
		corpConf:         corpConf,
		sourcePriority:   sourcePriority,
		cqlCorpora:       cqlCorpora,
		cqlCorpusAliases: cqlCorpusAliases,
		cqlTagsets:       cqlTagsets,
	}
}
