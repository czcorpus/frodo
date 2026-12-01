# frodo-mcp - text types search MCP server

A standalone MCP server that lets LLMs look up text type values (authors, titles,
genres, ...) of corpora - e.g. to find out that "J. K. Rowling" is stored as
`doc.author = "Rowling, Joanne K."` in `syn2020` before writing a CQL query.

It reads liveattrs tables (created by vert-tagextract via Frodo) **directly from the
database** - it does not need Frodo's HTTP API.

## Tools

* `text_types_search(corpus_id, query?, attr?, max_items?)` - search values; returns
  attribute, exact value, match quality (`exact` > `word` > `prefix` > `substring` > `fuzzy`),
  number of records and positions, and a ready-to-use CQL `within` expression.
  With an empty `query` and an `attr`, it lists the most frequent values of the attribute.
* `text_types_attributes(corpus_id, num_top_values?)` - available attributes, their
  cardinality and top values.
* `text_types_corpora(name_query, max_items?)` - corpora (and tables) with text type data whose ID
  contains `name_query` (case insensitive, min. 3 characters). Corpus IDs are read from tables
  (so e.g. `v13ud_cs` finds `intercorp_v13ud_cs` in the shared `intercorp_v13ud` table); they are
  loaded in the background on startup and cached for `indexTTLSecs`.

## How it works

* Tables are discovered via `information_schema` (`*_liveattrs_entry`); auxiliary
  columns (`id`, `poscount`, `wordcount`, `corpus_id`, `item_id`) are ignored and
  column names are mapped to Manatee notation (`doc_author` → `doc.author`).
* A corpus `X` is resolved to the `X_liveattrs_entry` table, or (parallel corpora)
  to the longest `P_liveattrs_entry` such that `X` starts with `P_` and the table
  contains rows with `corpus_id = X` (e.g. `intercorp_v13ud_cs` → `intercorp_v13ud`).
* On the first request for a corpus, distinct values of all attributes are loaded to
  memory (this can take ~10-25 s for tables with ~1M rows; use `prewarm`). Columns with
  more than `maxDistinctValues` (estimated from a sample) are searched via SQL `LIKE`
  instead (no fuzzy matching there). Indexes are refreshed in the background after `indexTTLSecs`.
* Matching is case and diacritics insensitive, all query words must match, single-letter
  words (initials) are ignored, ID-like attributes (`*.id`) are ranked lower.

## Running

```
make mcp
# stdio (default) - Frodo's own conf.json works too (uses its liveAttrs.db section)
./frodo-mcp conf.json
# streamable HTTP at /mcp (+ /health)
./frodo-mcp -mode http cmd/mcp/sample-conf.json
```

Environment variables: `CONF_PATH`, `MODE` (`stdio`|`http`), `LISTEN_ADDRESS`,
`LA_DB_HOST`, `LA_DB_NAME`, `LA_DB_USER`, `LA_DB_PASSWORD`, `LOG_PATH` (`stderr` or a file),
`LOG_LEVEL`. In stdio mode, logs go to stderr unless a file is configured.

Claude Code example:

```
claude mcp add text-types -e LA_DB_HOST=databases2 -e LA_DB_NAME=liveattrs \
  -e LA_DB_USER=vte -e LA_DB_PASSWORD=... -- /path/to/frodo-mcp
```

A read-only database user is recommended.
