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
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalize(t *testing.T) {
	assert.Equal(t, "capek, karel", normalize("Čapek, Karel"))
	assert.Equal(t, "zlutoucky kun", normalize("ŽLUŤOUČKÝ kůň"))
}

func TestNewSearchQueryDropsInitials(t *testing.T) {
	q := newSearchQuery("J. K. Rowling")
	assert.Equal(t, []string{"rowling"}, q.tokens)
	assert.Equal(t, "j k rowling", q.joined)

	q = newSearchQuery("K")
	assert.Equal(t, []string{"k"}, q.tokens)
}

func TestMatchValue(t *testing.T) {
	v := normalize("Rowling, Joanne K.")
	assert.Equal(t, matchWord, newSearchQuery("rowling").matchValue(v, false))
	assert.Equal(t, matchWord, newSearchQuery("J. K. Rowling").matchValue(v, false))
	assert.Equal(t, matchWord, newSearchQuery("Joanne Rowling").matchValue(v, false))
	assert.Equal(t, matchPrefix, newSearchQuery("rowl").matchValue(v, false))
	assert.Equal(t, matchSubstring, newSearchQuery("owlin").matchValue(v, false))
	assert.Equal(t, matchExact, newSearchQuery("rowling joanne k").matchValue(v, false))
	assert.Equal(t, matchNone, newSearchQuery("tolkien").matchValue(v, false))
	assert.Equal(t, matchNone, newSearchQuery("rowlink").matchValue(v, false))
	assert.Equal(t, matchFuzzy, newSearchQuery("rowlink").matchValue(v, true))
	assert.Equal(t, matchFuzzy, newSearchQuery("rouling").matchValue(v, true))
	assert.Equal(t, matchNone, newSearchQuery("tolkien").matchValue(v, true))
	assert.Equal(t, matchWord, newSearchQuery("capek").matchValue(normalize("Čapek, Karel"), false))
}

func TestColToAttr(t *testing.T) {
	assert.Equal(t, "doc.author", colToAttr("doc_author"))
	assert.Equal(t, "doc.first_published", colToAttr("doc_first_published"))
	assert.Equal(t, "foo", colToAttr("foo"))
}

func TestCQLWithin(t *testing.T) {
	assert.Equal(
		t,
		`within <doc author="Rowling, Joanne K\." />`,
		cqlWithin("doc_author", "Rowling, Joanne K."),
	)
	assert.Equal(
		t,
		`within <doc title="Foo \(bar\) \"baz\"" />`,
		cqlWithin("doc_title", `Foo (bar) "baz"`),
	)
}

func TestIDAttrsAreDemoted(t *testing.T) {
	idHit := newHit("text_id", valueEntry{Value: "cs:rowling-princ:00", Positions: 1000}, matchWord)
	authorHit := newHit("text_author", valueEntry{Value: "Rowlingová, Joanne K.", Positions: 10}, matchPrefix)
	assert.True(t, lessHit(authorHit, idHit))
	assert.False(t, lessHit(idHit, authorHit))
	assert.Equal(t, "word", idHit.Match) // reported match kind stays intact

	exactID := newHit("doc_id", valueEntry{Value: "rowling"}, matchExact)
	assert.True(t, lessHit(exactID, authorHit))
}

func TestFindColumns(t *testing.T) {
	ci := &corpusIndex{
		Columns: []*columnIndex{
			{Column: "doc_author"}, {Column: "doc_title"}, {Column: "text_author"},
		},
	}
	cols, err := ci.findColumns("doc.author")
	assert.NoError(t, err)
	assert.Len(t, cols, 1)

	cols, err = ci.findColumns("author")
	assert.NoError(t, err)
	assert.Len(t, cols, 2)

	_, err = ci.findColumns("doc.foo")
	assert.ErrorIs(t, err, ErrAttrNotFound)
}
