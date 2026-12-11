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
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// LemmaError is a type of a lemma defect found by ValidateLemma
type LemmaError string

const (
	LemmaErrorEmpty             LemmaError = "empty"
	LemmaErrorLeadingSpace      LemmaError = "leading-space"
	LemmaErrorTrailingSpace     LemmaError = "trailing-space"
	LemmaErrorMultipleSpaces    LemmaError = "multiple-spaces"
	LemmaErrorNonstandardSpace  LemmaError = "nonstandard-space"
	LemmaErrorNonstandardHyphen LemmaError = "nonstandard-hyphen"
	LemmaErrorInvalidChar       LemmaError = "invalid-char"
)

// LemmaIssue is a single defect of a lemma
type LemmaIssue struct {
	Type LemmaError
	// Detail lists the offending characters (if applicable)
	Detail string
}

// isLemmaChar tests for letters, digits and the apostrophe allowed in WaG queries
// (see QueryValidator in WaG, src/js/query/validation.ts). Letters are characters
// with the Unicode property Alphabetic.
func isLemmaChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.In(r, unicode.Nl, unicode.Other_Alphabetic) ||
		(r >= '0' && r <= '9') || r == '’'
}

// isNonstandardHyphen tests for hyphens WaG accepts but replaces by '-' in the query,
// so lemmas containing them cannot be found
func isNonstandardHyphen(r rune) bool {
	return r >= '‐' && r <= '—'
}

// fmtChars formats distinct characters along with their code points, e.g. "'.' U+002E"
func fmtChars(chars []rune) string {
	parts := make([]string, 0, len(chars))
	for _, r := range chars {
		part := fmt.Sprintf("%q %U", r, r)
		if !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, ", ")
}

// ValidateLemma returns all defects of the lemma, i.e. redundant spaces
// and characters which cannot be used in WaG queries
func ValidateLemma(lemma string) []LemmaIssue {
	trimmed := strings.TrimSpace(lemma)
	if trimmed == "" {
		return []LemmaIssue{{Type: LemmaErrorEmpty}}
	}

	var issues []LemmaIssue
	if strings.TrimLeftFunc(lemma, unicode.IsSpace) != lemma {
		issues = append(issues, LemmaIssue{Type: LemmaErrorLeadingSpace})
	}
	if strings.TrimRightFunc(lemma, unicode.IsSpace) != lemma {
		issues = append(issues, LemmaIssue{Type: LemmaErrorTrailingSpace})
	}

	var multipleSpaces, prevSpace bool
	for _, r := range trimmed {
		space := unicode.IsSpace(r)
		multipleSpaces = multipleSpaces || (space && prevSpace)
		prevSpace = space
	}
	if multipleSpaces {
		issues = append(issues, LemmaIssue{Type: LemmaErrorMultipleSpaces})
	}

	var spaces, hyphens, invalid []rune
	for _, r := range lemma {
		switch {
		case r == ' ' || r == '-' || isLemmaChar(r):
		case unicode.IsSpace(r):
			spaces = append(spaces, r)
		case isNonstandardHyphen(r):
			hyphens = append(hyphens, r)
		default:
			invalid = append(invalid, r)
		}
	}
	if len(spaces) > 0 {
		issues = append(issues, LemmaIssue{LemmaErrorNonstandardSpace, fmtChars(spaces)})
	}
	if len(hyphens) > 0 {
		issues = append(issues, LemmaIssue{LemmaErrorNonstandardHyphen, fmtChars(hyphens)})
	}
	if len(invalid) > 0 {
		issues = append(issues, LemmaIssue{LemmaErrorInvalidChar, fmtChars(invalid)})
	}
	return issues
}
