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

func testNotes() *corpusNotes {
	cn := &corpusNotes{}
	cn.add("", "", "corpus note")
	cn.add("doc", "", "doc is a whole document")
	cn.add("text", "", "text is an independent text within a doc")
	cn.add("text", "author", "use doc.author for authors of works")
	cn.add("text", "author", "corpus specific author note")
	cn.add("opus", "", "structure not present in the corpus")
	return cn
}

func TestNotesViewOnlyRelevant(t *testing.T) {
	v := testNotes().view([]string{"text_author"}, true)
	assert.Equal(t, []string{"corpus note"}, v.Corpus)
	assert.Equal(
		t,
		map[string][]string{"text": {"text is an independent text within a doc"}},
		v.Structures,
	)
	assert.Equal(
		t,
		map[string][]string{
			"text.author": {"use doc.author for authors of works", "corpus specific author note"},
		},
		v.Attributes,
	)
}

func TestNotesViewWithoutAttrs(t *testing.T) {
	v := testNotes().view([]string{"doc_title", "text_author"}, false)
	assert.Nil(t, v.Attributes)
	assert.Len(t, v.Structures, 2)
	assert.NotContains(t, v.Structures, "opus")
}

func TestNotesViewNoCols(t *testing.T) {
	v := testNotes().view(nil, true)
	assert.Equal(t, []string{"corpus note"}, v.Corpus)
	assert.Nil(t, v.Structures)
	assert.Nil(t, v.Attributes)
}

func TestNotesViewEmpty(t *testing.T) {
	cn := &corpusNotes{}
	cn.add("opus", "", "irrelevant")
	assert.Nil(t, cn.view([]string{"doc_title"}, true))
	var nilNotes *corpusNotes
	assert.Nil(t, nilNotes.view([]string{"doc_title"}, true))
}
