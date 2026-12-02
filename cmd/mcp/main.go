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

// frodo-mcp is a standalone MCP server providing search in text types
// (liveattrs tables created by vert-tagextract) for LLMs. It accesses
// the liveattrs database directly - i.e. it does not need a running Frodo.
//
// Configuration: a JSON file (CONF_PATH env or the first CLI argument; Frodo's
// own config works too via its `liveAttrs.db` section) and/or env. variables
// MODE (stdio|http), LISTEN_ADDRESS, LA_DB_HOST, LA_DB_NAME, LA_DB_USER,
// LA_DB_PASSWORD, LOG_PATH, LOG_LEVEL.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/czcorpus/cnc-gokit/logging"
	"github.com/mark3labs/mcp-go/server"
	"github.com/rs/zerolog/log"
)

var (
	version   string
	buildDate string
	gitCommit string
)

func normVersionInfo(v string) string {
	return strings.TrimLeft(strings.Trim(v, "'"), "v")
}

func main() {
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Text types (liveattrs) search MCP server\n\n")
		fmt.Fprintf(os.Stderr, "Usage: %s [options] [config.json]\n\n", os.Args[0])
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nEnvironment: CONF_PATH, MODE, LISTEN_ADDRESS, LA_DB_HOST, LA_DB_NAME, "+
			"LA_DB_USER, LA_DB_PASSWORD, LOG_PATH, LOG_LEVEL\n")
	}
	mode := flag.String("mode", "", "running mode: stdio or http (env MODE, default stdio)")
	flag.Parse()

	confPath := os.Getenv("CONF_PATH")
	if flag.NArg() > 0 {
		confPath = flag.Arg(0)
	}
	conf, err := LoadConf(confPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
	if *mode == "" {
		*mode = os.Getenv("MODE")
	}
	if *mode == "" {
		*mode = dfltMode
	}
	if *mode != "stdio" && *mode != "http" {
		fmt.Fprintf(os.Stderr, "invalid mode: %s\n", *mode)
		os.Exit(1)
	}
	if *mode == "http" && conf.Server.ListenAddress == "" {
		fmt.Fprintf(os.Stderr, "server.listenAddress (or LISTEN_ADDRESS) must be set in http mode\n")
		os.Exit(1)
	}
	// note: with an empty path, logging goes to stderr which is safe also for stdio mode
	logging.SetupLogging(conf.Logging)

	store, err := NewStore(conf)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to initialize")
	}
	defer store.Close()
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := store.Ping(pingCtx); err != nil {
		log.Warn().Err(err).Msg("database not available (yet)")
	}
	cancel()

	go func() {
		if err := store.WarmCorpusIDs(context.Background()); err != nil {
			log.Error().Err(err).Msg("failed to load corpus IDs of liveattrs tables")
		}
	}()

	for _, corp := range conf.Prewarm {
		go func() {
			if _, err := store.GetIndex(context.Background(), corp); err != nil {
				log.Error().Err(err).Str("corpus", corp).Msg("failed to prewarm index")
			}
		}()
	}

	srv := server.NewMCPServer(
		"frodo-text-types",
		normVersionInfo(version),
		server.WithToolCapabilities(false),
		server.WithInstructions(
			"Tools for searching text types (structural attribute values like authors, titles, "+
				"genres, publication years) of corpora. Use `text_types_search` to find out the exact "+
				"form of a value (and its attribute) before writing a CQL query restricted to some texts. "+
				"Responses may contain `usageNotes` describing corpus-specific meaning of structures and "+
				"attributes - follow them when choosing between similar attributes.",
		),
	)
	registerTools(srv, &Engine{store: store}, conf)

	switch *mode {
	case "stdio":
		log.Info().Msg("starting text types MCP server (stdio)")
		if err := server.ServeStdio(srv); err != nil {
			log.Fatal().Err(err).Msg("server error")
		}

	case "http":
		httpServer := server.NewStreamableHTTPServer(srv, server.WithEndpointPath("/mcp"))
		mux := http.NewServeMux()
		mux.Handle("/mcp", httpServer)
		mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			defer cancel()
			if err := store.Ping(ctx); err != nil {
				http.Error(w, "database unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Write([]byte("ok"))
		})
		hs := &http.Server{Addr: conf.Server.ListenAddress, Handler: mux}
		go func() {
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
			<-sig
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			hs.Shutdown(ctx)
		}()
		log.Info().
			Str("address", conf.Server.ListenAddress).
			Str("version", normVersionInfo(version)).
			Str("buildDate", normVersionInfo(buildDate)).
			Str("gitCommit", normVersionInfo(gitCommit)).
			Msg("starting text types MCP server (streamable HTTP at /mcp)")
		if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Send()
		}
	}
}
