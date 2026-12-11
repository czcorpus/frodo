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
	"context"
	"flag"
	"fmt"
	"frodo/cnf"
	"frodo/db/mysql"
	"frodo/ujc/lex"
	"frodo/ujc/lex/assc"
	"frodo/ujc/lex/general"
	"frodo/ujc/lex/ijp"
	"frodo/ujc/lex/ssc"
	"os"
	"os/signal"
	"syscall"

	"github.com/rs/zerolog/log"
)

type cmdAction string

const (
	cmdActionImport         cmdAction = "import"
	cmdActionUpdate         cmdAction = "update"
	cmdActionGenerateSearch cmdAction = "generate-search"
	cmdActionGenerateSugg   cmdAction = "generate-suggestions"
	cmdActionTest           cmdAction = "test"
	cmdActionTestSave       cmdAction = "test-save"
	cmdActionUnreachable    cmdAction = "unreachable"
	cmdActionValidate       cmdAction = "validate"
)

// Import subcommand flags
type importArgs struct {
	configPath  string
	inputFile   string
	serviceType string
	dryRun      bool
	expand      bool
	strip       bool
}

// Update subcommand flags
type updateArgs struct {
	targetID    string
	serviceType string
	force       bool
}

// GenerateSearch subcommand flags
type generateSearchArgs struct {
	configPath string
	corpname   string
}

type testArgs struct {
	verbose bool
	check   string
}

type saveArgs struct {
	term string
}

func runIjpImport(args importArgs) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conf := cnf.LoadConfig(args.configPath)
	db, err := mysql.OpenDB(*conf.LiveAttrs.DB)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	log.Info().Msg("Pruning old IJP data")
	if err := lex.PruneData(ctx, tx, lex.SourceIJP); err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	log.Info().Msg("Reading IJP data from TSV file")
	data, err := ijp.ReadTSV(ctx, args.inputFile)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	for chunk := range data {
		if chunk.Error != nil {
			if chunk.NotFatal {
				log.Warn().Err(chunk.Error).Msg("skipping line")
				continue
			}
			log.Fatal().Err(chunk.Error).Msg("failed to import data")
		}
		if err := ijp.InsertDictChunk(ctx, tx, chunk.Items); err != nil {
			log.Fatal().Err(err).Msg("failed to import data")
		}
	}
	tx.Commit()

}

func runIjpUpdate(args updateArgs) error {
	fmt.Printf("Running IJP update: targetID=%s, force=%v\n", args.targetID, args.force)
	// TODO: implement update logic
	return nil
}

func runAsscImport(args importArgs) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conf := cnf.LoadConfig(args.configPath)
	db, err := mysql.OpenDB(*conf.LiveAttrs.DB)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	log.Info().Msg("Pruning old ASSC data")
	if err := lex.PruneData(ctx, tx, lex.SourceASSC); err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	log.Info().Msg("Reading ASSC data from TSV file")
	data, err := assc.ReadTSV(ctx, args.inputFile)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	for chunk := range data {
		if chunk.Error != nil {
			if chunk.NotFatal {
				log.Warn().Err(chunk.Error).Msg("skipping line")
				continue
			}
			log.Fatal().Err(chunk.Error).Msg("failed to import data")
		}
		if err := assc.InsertDictChunk(ctx, tx, chunk.Items); err != nil {
			log.Fatal().Err(err).Msg("failed to import data")
		}
	}
	tx.Commit()

}

func runAsscUpdate(args updateArgs) error {
	fmt.Printf("Running ASSC update: targetID=%s, force=%v\n", args.targetID, args.force)
	// TODO: implement update logic
	return nil
}

func runSscImport(args importArgs) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conf := cnf.LoadConfig(args.configPath)
	db, err := mysql.OpenDB(*conf.LiveAttrs.DB)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	log.Info().Msg("Pruning old SSC data")
	if err := lex.PruneData(ctx, tx, lex.SourceSSC); err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	log.Info().Msg("Reading SSC data from TSV file")
	data, err := ssc.ReadTSV(ctx, args.inputFile, args.strip, args.expand)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to import data")
	}

	for chunk := range data {
		if chunk.Error != nil {
			if chunk.NotFatal {
				log.Warn().Err(chunk.Error).Msg("skipping line")
				continue
			}
			log.Fatal().Err(chunk.Error).Msg("failed to import data")
		}
		if err := ssc.InsertDictChunk(ctx, tx, chunk.Items); err != nil {
			log.Fatal().Err(err).Msg("failed to import data")
		}
	}
	tx.Commit()

}

func runSscUpdate(args updateArgs) error {
	fmt.Printf("Running SSC update: targetID=%s, force=%v\n", args.targetID, args.force)
	// TODO: implement update logic
	return nil
}

func runGenerateLexSuggestionsTable(configPath string) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conf := cnf.LoadConfig(configPath)
	db, err := mysql.OpenDB(*conf.LiveAttrs.DB)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to generate lex_suggestions table data")
	}
	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to generate lex_suggestions table data")
	}
	if err := general.GenerateLexSuggestionsTable(ctx, tx); err != nil {
		tx.Rollback()
		log.Fatal().Err(err).Msg("failed to generate lex_suggestions table data")
	}
	if err := tx.Commit(); err != nil {
		log.Fatal().Err(err).Msg("failed to generate lex_suggestions table data")
	}
	log.Info().Msg("...DONE")
}

func runGenerateLexSearchTable(args generateSearchArgs) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	conf := cnf.LoadConfig(args.configPath)
	db, err := mysql.OpenDB(*conf.LiveAttrs.DB)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to generate lex_search table data")
	}

	tx, err := db.DB().BeginTx(ctx, nil)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to generate lex_search table data")
	}

	err = general.GenerateLexSearchTable(ctx, tx, args.corpname)
	if err != nil {
		log.Fatal().Err(err).Msg("failed to generate lex_search table data")
	}
	tx.Commit()
	if err == nil {
		log.Info().Msg("...DONE")
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: %s <command> [options]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Commands: %s, %s, %s, %s, %s, %s, %s, %s\n", cmdActionImport, cmdActionUpdate, cmdActionGenerateSearch, cmdActionGenerateSugg, cmdActionTest, cmdActionTestSave, cmdActionUnreachable, cmdActionValidate)
		os.Exit(1)
	}

	// Create subcommand flag sets
	importCmd := flag.NewFlagSet(string(cmdActionImport), flag.ExitOnError)
	updateCmd := flag.NewFlagSet(string(cmdActionUpdate), flag.ExitOnError)
	generateSearchCmd := flag.NewFlagSet(string(cmdActionGenerateSearch), flag.ExitOnError)
	testCmd := flag.NewFlagSet(string(cmdActionTest), flag.ExitOnError)
	saveCmd := flag.NewFlagSet(string(cmdActionTestSave), flag.ExitOnError)
	unreachableCmd := flag.NewFlagSet(string(cmdActionUnreachable), flag.ExitOnError)

	// Define flags for import subcommand
	var importOpts importArgs
	importCmd.StringVar(&importOpts.serviceType, "service", "", "type of service data to import (required)")
	importCmd.BoolVar(&importOpts.dryRun, "dry-run", false, "perform a dry run without making changes")
	importCmd.BoolVar(&importOpts.expand, "expand", false, "expand lemmas with optional parts in parentheses, e.g. blondýn(k)a -> blondýna, blondýnka (ssc only)")
	importCmd.BoolVar(&importOpts.strip, "strip", false, "strip leading/trailing ~ and * from lemmas (ssc only)")

	// Define flags for update subcommand
	var updateOpts updateArgs
	updateCmd.StringVar(&updateOpts.serviceType, "service", "", "type of service data to import (required)")
	updateCmd.StringVar(&updateOpts.targetID, "id", "", "target ID to update")
	updateCmd.BoolVar(&updateOpts.force, "force", false, "force update even if conflicts exist")

	// Define flags for update subcommand
	var generateSearchOpts generateSearchArgs
	generateSearchCmd.StringVar(&generateSearchOpts.corpname, "corpname", "", "corpus used for term lemmatization (required)")

	// Define flags for test variant subcommand
	var testOpts testArgs
	testCmd.BoolVar(&testOpts.verbose, "verbose", false, "display expected/actual on fail")
	testCmd.StringVar(&testOpts.check, "check", string(testCheckAll), "checked data: all, sources (variant data without CQL), cql")

	// Define flags for save variant subcommand
	var saveOpts saveArgs

	// Define flags for unreachable subcommand
	var unreachableOpts unreachableArgs
	unreachableCmd.StringVar(&unreachableOpts.outDir, "out", ".", "directory for the result TSV files")
	unreachableCmd.IntVar(&unreachableOpts.workers, "workers", 8, "number of parallel workers")
	unreachableCmd.IntVar(&unreachableOpts.limit, "limit", 0, "analyze only first N lemmas (for testing)")

	// Parse based on subcommand
	switch cmdAction(os.Args[1]) {
	case cmdActionImport:
		if err := importCmd.Parse(os.Args[2:]); err != nil {
			os.Exit(1)
		}
		importOpts.configPath = importCmd.Arg(0)
		importOpts.inputFile = importCmd.Arg(1)
		if importOpts.serviceType == "" {
			fmt.Fprintf(os.Stderr, "missing required flag -service\n")
			importCmd.Usage()
			os.Exit(1)
		}

		switch importOpts.serviceType {
		case "ijp":
			runIjpImport(importOpts)
		case "assc":
			runAsscImport(importOpts)
		case "ssc":
			runSscImport(importOpts)
		default:
			fmt.Fprintf(os.Stderr, "Unknown service type: %s\n", importOpts.serviceType)
			os.Exit(1)
		}

	case cmdActionUpdate:
		err := updateCmd.Parse(os.Args[2:])
		if err != nil {
			os.Exit(1)
		}

		switch updateOpts.serviceType {
		case "ijp":
			err = runIjpUpdate(updateOpts)
		case "assc":
			err = runAsscUpdate(updateOpts)
		case "ssc":
			err = runSscUpdate(updateOpts)
		default:
			fmt.Fprintf(os.Stderr, "Unknown service type: %s\n", updateOpts.serviceType)
			os.Exit(1)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "update failed: %v\n", err)
			os.Exit(1)
		}

	case cmdActionGenerateSearch:
		if err := generateSearchCmd.Parse(os.Args[2:]); err != nil {
			os.Exit(1)
		}
		generateSearchOpts.configPath = generateSearchCmd.Arg(0)
		runGenerateLexSearchTable(generateSearchOpts)

	case cmdActionGenerateSugg:
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: %s %s <config>\n", os.Args[0], cmdActionGenerateSugg)
			os.Exit(1)
		}
		runGenerateLexSuggestionsTable(os.Args[2])

	case cmdActionTest:
		if err := testCmd.Parse(os.Args[2:]); err != nil {
			os.Exit(1)
		}
		if err := runVariantTest(testCmd.Arg(0), testCheck(testOpts.check), testOpts.verbose); err != nil {
			fmt.Fprintf(os.Stderr, "test failed: %v\n", err)
			os.Exit(1)
		}

	case cmdActionTestSave:
		if err := saveCmd.Parse(os.Args[2:]); err != nil {
			os.Exit(1)
		}
		saveOpts.term = saveCmd.Arg(1)
		if saveOpts.term == "" {
			fmt.Fprintf(os.Stderr, "term must be provided\n")
			os.Exit(1)
		}
		if err := saveVariantData(saveCmd.Arg(0), saveOpts.term); err != nil {
			fmt.Fprintf(os.Stderr, "saving test data failed: %v\n", err)
			os.Exit(1)
		}

	case cmdActionUnreachable:
		if err := unreachableCmd.Parse(os.Args[2:]); err != nil {
			os.Exit(1)
		}
		unreachableOpts.configPath = unreachableCmd.Arg(0)
		if unreachableOpts.configPath == "" {
			fmt.Fprintf(os.Stderr, "Usage: %s %s [options] <config>\n", os.Args[0], cmdActionUnreachable)
			os.Exit(1)
		}
		if err := runUnreachableAnalysis(unreachableOpts); err != nil {
			fmt.Fprintf(os.Stderr, "analysis failed: %v\n", err)
			os.Exit(1)
		}

	case cmdActionValidate:
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: %s %s <config>\n", os.Args[0], cmdActionValidate)
			os.Exit(1)
		}
		valid, err := runValidation(os.Args[2])
		if err != nil {
			fmt.Fprintf(os.Stderr, "validation failed: %v\n", err)
			os.Exit(1)
		}
		if !valid {
			os.Exit(1)
		}

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", os.Args[1])
		fmt.Fprintf(os.Stderr, "Commands: %s, %s, %s, %s, %s, %s, %s, %s\n", cmdActionImport, cmdActionUpdate, cmdActionGenerateSearch, cmdActionGenerateSugg, cmdActionTest, cmdActionTestSave, cmdActionUnreachable, cmdActionValidate)
		os.Exit(1)
	}
}
