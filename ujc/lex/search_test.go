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
	"frodo/dictionary"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSplitReflexive(t *testing.T) {
	base, particle := splitReflexive("smát se")
	assert.Equal(t, "smát", base)
	assert.Equal(t, "se", particle)

	base, particle = splitReflexive("smát")
	assert.Equal(t, "smát", base)
	assert.Equal(t, "", particle)

	// a single word is never split
	base, particle = splitReflexive("se")
	assert.Equal(t, "se", base)
	assert.Equal(t, "", particle)
}

func TestSearchedLexTerm(t *testing.T) {
	// candidate found by the term without particle
	assert.Equal(t, "smát se", searchedLexTerm("smát", "smát se"))
	// candidate found by another particle variant
	assert.Equal(t, "smát si", searchedLexTerm("smát se", "smát si"))
	assert.Equal(t, "smát", searchedLexTerm("smát se", "smát"))
	// inflected form, candidate is the lemma
	assert.Equal(t, "pes", searchedLexTerm("pes", "psa"))
	assert.Equal(t, "smát se", searchedLexTerm("smát", "smál se"))
}

func TestIsSearchedSublemma(t *testing.T) {
	entry := dictionary.Lemma{
		Lemma:     "rekursivní",
		Sublemmas: []dictionary.Sublemma{{Value: "rekurzivní"}},
		Forms: []dictionary.Form{
			{Value: "rekurzivního", Sublemma: "rekurzivní"},
			{Value: "rekursivního", Sublemma: ""},
		},
	}
	assert.True(t, isSearchedSublemma(entry, "rekurzivní"))
	assert.True(t, isSearchedSublemma(entry, "Rekurzivní"))
	assert.True(t, isSearchedSublemma(entry, "rekurzivního"))
	assert.False(t, isSearchedSublemma(entry, "rekursivní"))
	assert.False(t, isSearchedSublemma(entry, "rekursivního"))
	assert.False(t, isSearchedSublemma(dictionary.Lemma{Lemma: "rekursivní"}, "rekursivní"))

	verb := dictionary.Lemma{Lemma: "smát", Sublemmas: []dictionary.Sublemma{{Value: "smát"}}}
	assert.True(t, isSearchedSublemma(verb, "smát se"))
}
