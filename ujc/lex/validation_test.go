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
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateLemma(t *testing.T) {
	tests := []struct {
		lemma    string
		expected []LemmaError
	}{
		{"příliš", nil},
		{"vysoká škola", nil},
		{"česko-slovenský", nil},
		{"-li", nil},
		{"4x4", nil},
		{"d’Artagnan", nil},
		{"", []LemmaError{LemmaErrorEmpty}},
		{"  ", []LemmaError{LemmaErrorEmpty}},
		{" pes", []LemmaError{LemmaErrorLeadingSpace}},
		{"pes ", []LemmaError{LemmaErrorTrailingSpace}},
		{"  pes", []LemmaError{LemmaErrorLeadingSpace}},
		{" a  b ", []LemmaError{LemmaErrorLeadingSpace, LemmaErrorTrailingSpace, LemmaErrorMultipleSpaces}},
		{"a b", []LemmaError{LemmaErrorNonstandardSpace}},
		{"a \tb", []LemmaError{LemmaErrorMultipleSpaces, LemmaErrorNonstandardSpace}},
		{"česko–slovenský", []LemmaError{LemmaErrorNonstandardHyphen}},
		{"např.", []LemmaError{LemmaErrorInvalidChar}},
		{"blondýn(k)a", []LemmaError{LemmaErrorInvalidChar}},
		{"d'Artagnan", []LemmaError{LemmaErrorInvalidChar}},
		// a hyphen must not hide other invalid characters
		{"a-b*", []LemmaError{LemmaErrorInvalidChar}},
		// decomposed "á", zero width space, invalid UTF-8
		{"á", []LemmaError{LemmaErrorInvalidChar}},
		{"a​b", []LemmaError{LemmaErrorInvalidChar}},
		{"a\xff", []LemmaError{LemmaErrorInvalidChar}},
	}
	for _, tt := range tests {
		t.Run(tt.lemma, func(t *testing.T) {
			var types []LemmaError
			for _, issue := range ValidateLemma(tt.lemma) {
				types = append(types, issue.Type)
			}
			assert.Equal(t, tt.expected, types)
		})
	}
}

func TestValidateLemmaDetail(t *testing.T) {
	assert.Equal(
		t,
		[]LemmaIssue{{LemmaErrorInvalidChar, "'(' U+0028, ')' U+0029"}},
		ValidateLemma("a(b)(c)"),
	)
}
