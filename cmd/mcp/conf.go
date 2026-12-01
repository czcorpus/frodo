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
	"encoding/json"
	"fmt"
	"os"

	"github.com/czcorpus/cnc-gokit/logging"
)

const (
	dfltMaxDistinctValues = 200000
	dfltIndexTTLSecs      = 6 * 3600
	dfltTablesTTLSecs     = 600
	dfltMaxOpenConns      = 8
	dfltToolTimeoutSecs   = 60
	dfltMode              = "stdio"
)

type DBConf struct {
	Host         string `json:"host"`
	Name         string `json:"name"`
	User         string `json:"user"`
	Password     string `json:"password"`
	MaxOpenConns int    `json:"maxOpenConns"`
}

type ServerConf struct {
	ListenAddress string `json:"listenAddress"`
}

type Conf struct {
	DB DBConf `json:"db"`

	// LiveAttrs makes the server compatible with Frodo's configuration
	// file - if `db` is not set, `liveAttrs.db` is used instead.
	LiveAttrs *struct {
		DB *DBConf `json:"db"`
	} `json:"liveAttrs,omitempty"`

	Server  ServerConf          `json:"server"`
	Logging logging.LoggingConf `json:"logging"`

	// MaxDistinctValues specifies max. number of distinct values of an attribute
	// kept in memory. Attributes with more values are searched via SQL.
	MaxDistinctValues int `json:"maxDistinctValues"`

	// IndexTTLSecs specifies how long is an in-memory index of a corpus considered
	// fresh. After that, it is rebuilt in the background on the next request.
	IndexTTLSecs int `json:"indexTTLSecs"`

	// TablesTTLSecs specifies how often we look for new/changed liveattrs tables
	TablesTTLSecs int `json:"tablesTTLSecs"`

	// ToolTimeoutSecs limits how long a tool call waits (e.g. for an index
	// of a large corpus to be built)
	ToolTimeoutSecs int `json:"toolTimeoutSecs"`

	// Prewarm lists corpora whose indexes should be built on startup
	Prewarm []string `json:"prewarm"`
}

// LoadConf loads a configuration file (if path is non-empty)
// and applies environment variable overrides and defaults.
func LoadConf(path string) (*Conf, error) {
	conf := &Conf{}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("failed to load config: %w", err)
		}
		if err := json.Unmarshal(data, conf); err != nil {
			return nil, fmt.Errorf("failed to parse config: %w", err)
		}
		if conf.DB.Host == "" && conf.LiveAttrs != nil && conf.LiveAttrs.DB != nil {
			conf.DB = *conf.LiveAttrs.DB
		}
	}
	setFromEnv(&conf.DB.Host, "LA_DB_HOST")
	setFromEnv(&conf.DB.Name, "LA_DB_NAME")
	setFromEnv(&conf.DB.User, "LA_DB_USER")
	setFromEnv(&conf.DB.Password, "LA_DB_PASSWORD")
	setFromEnv(&conf.Server.ListenAddress, "LISTEN_ADDRESS")
	if v := os.Getenv("LOG_PATH"); v != "" {
		if v == "stderr" {
			conf.Logging.Path = ""

		} else {
			conf.Logging.Path = v
		}
	}
	if v := os.Getenv("LOG_LEVEL"); v != "" {
		conf.Logging.Level = logging.LogLevel(v)
	}

	if conf.Logging.Level == "" {
		conf.Logging.Level = "info"
	}
	if conf.DB.MaxOpenConns <= 0 {
		conf.DB.MaxOpenConns = dfltMaxOpenConns
	}
	if conf.MaxDistinctValues <= 0 {
		conf.MaxDistinctValues = dfltMaxDistinctValues
	}
	if conf.IndexTTLSecs <= 0 {
		conf.IndexTTLSecs = dfltIndexTTLSecs
	}
	if conf.TablesTTLSecs <= 0 {
		conf.TablesTTLSecs = dfltTablesTTLSecs
	}
	if conf.ToolTimeoutSecs <= 0 {
		conf.ToolTimeoutSecs = dfltToolTimeoutSecs
	}
	if conf.DB.Host == "" || conf.DB.Name == "" || conf.DB.User == "" {
		return nil, fmt.Errorf(
			"database not configured (use config `db` / `liveAttrs.db` or LA_DB_HOST, LA_DB_NAME, LA_DB_USER, LA_DB_PASSWORD)")
	}
	return conf, nil
}

func setFromEnv(target *string, name string) {
	if v := os.Getenv(name); v != "" {
		*target = v
	}
}
