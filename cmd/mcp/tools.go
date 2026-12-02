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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/rs/zerolog/log"
)

const (
	dfltMaxItems     = 20
	maxMaxItems      = 500
	dfltNumTopValues = 5

	minCorpusQueryLen   = 3
	dfltMaxCorporaItems = 30
)

// usageNotesToolDesc describes optional usage notes in tool responses
const usageNotesToolDesc = "The response may contain `usageNotes` describing corpus-specific conventions " +
	"(e.g. which of similar attributes like `doc.author` and `text.author` to use) - always follow them " +
	"when choosing an attribute for a query."

type toolHandler = server.ToolHandlerFunc

// withLogging adds timeout and logging to a tool handler
func withLogging(name string, timeout time.Duration, fn toolHandler) toolHandler {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		t0 := time.Now()
		ans, err := fn(ctx, request)
		evt := log.Info()
		if err != nil {
			evt = log.Error().Err(err)

		} else if ans != nil && ans.IsError {
			evt = log.Warn()
		}
		evt.
			Str("tool", name).
			Any("args", request.GetArguments()).
			Float64("procTimeSecs", time.Since(t0).Seconds()).
			Bool("isError", ans != nil && ans.IsError).
			Msg("MCP tool call")
		return ans, err
	}
}

func jsonResult(data any) (*mcp.CallToolResult, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // keep CQL like `<doc author="..." />` readable
	if err := enc.Encode(data); err != nil {
		return nil, err
	}
	return mcp.NewToolResultText(strings.TrimSpace(buf.String())), nil
}

// errResult converts "user" errors (unknown corpus etc.) to tool errors
// the model can react to.
func errResult(err error) (*mcp.CallToolResult, error) {
	return mcp.NewToolResultError(err.Error()), nil
}

func readOnlyAnnotations() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithOpenWorldHintAnnotation(false),
		mcp.WithDestructiveHintAnnotation(false),
	}
}

func clampMaxItems(v int) int {
	if v <= 0 {
		return dfltMaxItems
	}
	if v > maxMaxItems {
		return maxMaxItems
	}
	return v
}

func registerTools(srv *server.MCPServer, eng *Engine, conf *Conf) {
	timeout := time.Duration(conf.ToolTimeoutSecs) * time.Second

	// ---- text_types_search

	opts := []mcp.ToolOption{
		mcp.WithDescription(
			"Search for values of text types (= structural attributes describing texts/documents, " +
				"e.g. author, title, publication year, genre, source language) of a corpus. " +
				"Use this to find out how exactly a value is written in a corpus before using it in a CQL query - " +
				"e.g. query `rowling` finds `doc.author = \"Rowling, Joanne K.\"`. " +
				"Matching is case and diacritics insensitive, all query words must match (initials are ignored) " +
				"and a fuzzy (typo-tolerant) matching is used as a fallback. " +
				"Each hit contains the attribute name, the exact value, match quality (exact > word > prefix > substring > fuzzy), " +
				"number of records (typically documents) and corpus positions (tokens) having the value " +
				"and a ready-to-use CQL `within` expression. " +
				"If `query` is empty and `attr` is set, the most frequent values of the attribute are listed. " +
				usageNotesToolDesc,
		),
		mcp.WithString(
			"corpus_id",
			mcp.Required(),
			mcp.Description("An ID of a corpus to search in (e.g. `syn2020`, `intercorp_v16ud_cs`)"),
		),
		mcp.WithString(
			"query",
			mcp.Description("A searched (partial) value - e.g. a name, a title, a word"),
		),
		mcp.WithString(
			"attr",
			mcp.Description(
				"Optional structural attribute to search in, e.g. `doc.author`, `text.title`. "+
					"A bare attribute name (e.g. `author`) matches the attribute in any structure. "+
					"If omitted, all the attributes are searched."),
		),
		mcp.WithNumber(
			"max_items",
			mcp.Description("Maximum number of returned values"),
			mcp.DefaultNumber(dfltMaxItems),
		),
	}
	srv.AddTool(
		mcp.NewTool("text_types_search", append(opts, readOnlyAnnotations()...)...),
		withLogging(
			"text_types_search",
			timeout,
			func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				corpusID, err := request.RequireString("corpus_id")
				if err != nil {
					return errResult(err)
				}
				ans, err := eng.Search(
					ctx,
					corpusID,
					request.GetString("query", ""),
					request.GetString("attr", ""),
					clampMaxItems(request.GetInt("max_items", dfltMaxItems)),
				)
				if err != nil {
					return toolError(err)
				}
				return jsonResult(ans)
			},
		),
	)

	// ---- text_types_attributes

	opts = []mcp.ToolOption{
		mcp.WithDescription(
			"List all text type attributes (structural attributes like `doc.author`, `text.srclang`) available " +
				"for a corpus, along with their number of distinct values and a few most frequent values " +
				"(the values show the exact format, e.g. `en: angličtina`, which must be used in CQL queries). " +
				usageNotesToolDesc,
		),
		mcp.WithString(
			"corpus_id",
			mcp.Required(),
			mcp.Description("An ID of a corpus"),
		),
		mcp.WithNumber(
			"num_top_values",
			mcp.Description("Number of most frequent values listed for each attribute"),
			mcp.DefaultNumber(dfltNumTopValues),
		),
	}
	srv.AddTool(
		mcp.NewTool("text_types_attributes", append(opts, readOnlyAnnotations()...)...),
		withLogging(
			"text_types_attributes",
			timeout,
			func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				corpusID, err := request.RequireString("corpus_id")
				if err != nil {
					return errResult(err)
				}
				numTop := request.GetInt("num_top_values", dfltNumTopValues)
				if numTop < 0 {
					numTop = 0
				} else if numTop > 50 {
					numTop = 50
				}
				ans, err := eng.Attributes(ctx, corpusID, numTop)
				if err != nil {
					return toolError(err)
				}
				return jsonResult(ans)
			},
		),
	)

	// ---- text_types_corpora

	opts = []mcp.ToolOption{
		mcp.WithDescription(
			"Find corpora with searchable text types by (a part of) their ID, along with their attributes. " +
				"Corpora of a parallel corpus (e.g. `intercorp_v16ud_cs`, `intercorp_v16ud_en`) may share a single table.",
		),
		mcp.WithString(
			"name_query",
			mcp.Required(),
			mcp.MinLength(minCorpusQueryLen),
			mcp.Description(fmt.Sprintf(
				"A part of a corpus ID to search for (case insensitive, at least %d characters), "+
					"e.g. `syn`, `intercorp`, `v16ud_cs`", minCorpusQueryLen)),
		),
		mcp.WithNumber(
			"max_items",
			mcp.Description("Maximum number of returned tables"),
			mcp.DefaultNumber(dfltMaxCorporaItems),
		),
	}
	srv.AddTool(
		mcp.NewTool("text_types_corpora", append(opts, readOnlyAnnotations()...)...),
		withLogging(
			"text_types_corpora",
			timeout,
			func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				nameQuery, err := request.RequireString("name_query")
				if err != nil {
					return errResult(err)
				}
				nameQuery = strings.TrimSpace(nameQuery)
				if len([]rune(nameQuery)) < minCorpusQueryLen {
					return errResult(fmt.Errorf(
						"name_query must be at least %d characters long", minCorpusQueryLen))
				}
				maxItems := request.GetInt("max_items", dfltMaxCorporaItems)
				if maxItems <= 0 {
					maxItems = dfltMaxCorporaItems
				} else if maxItems > maxMaxItems {
					maxItems = maxMaxItems
				}
				items, total, err := eng.store.ListCorpora(ctx, nameQuery, maxItems)
				if err != nil {
					return toolError(err)
				}
				return jsonResult(corporaResult{
					NameQuery:    nameQuery,
					TotalMatches: total,
					Truncated:    total > len(items),
					Tables:       items,
				})
			},
		),
	)
}

type corporaResult struct {
	NameQuery    string           `json:"nameQuery"`
	TotalMatches int              `json:"totalMatches"`
	Truncated    bool             `json:"truncated"`
	Tables       []corpusListItem `json:"tables"`
}

// toolError reports expected (user/model caused) errors as tool results
// and other errors as protocol-level errors.
func toolError(err error) (*mcp.CallToolResult, error) {
	if errors.Is(err, ErrCorpusNotFound) || errors.Is(err, ErrAttrNotFound) ||
		errors.Is(err, context.DeadlineExceeded) {
		return errResult(err)
	}
	// still report as a tool error so the model gets a meaningful message,
	// but log it as an error
	log.Error().Err(err).Msg("tool execution failed")
	return mcp.NewToolResultErrorFromErr("failed to search text types", err), nil
}
