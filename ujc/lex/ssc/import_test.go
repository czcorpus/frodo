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

package ssc

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExpandParentheses(t *testing.T) {
	ans, err := expandParentheses("blondýn(k)a")
	assert.NoError(t, err)
	assert.Equal(t, []string{"blondýna", "blondýnka"}, ans)

	ans, err = expandParentheses("pes")
	assert.NoError(t, err)
	assert.Equal(t, []string{"pes"}, ans)

	ans, err = expandParentheses("(a)b(c)")
	assert.NoError(t, err)
	assert.Equal(t, []string{"b", "bc", "ab", "abc"}, ans)

	ans, err = expandParentheses("hýbat (se)")
	assert.NoError(t, err)
	assert.Equal(t, []string{"hýbat", "hýbat se"}, ans)

	ans, err = expandParentheses("dát (si) pozor")
	assert.NoError(t, err)
	assert.Equal(t, []string{"dát pozor", "dát si pozor"}, ans)

	ans, err = expandParentheses("(se) hýbat")
	assert.NoError(t, err)
	assert.Equal(t, []string{"hýbat", "se hýbat"}, ans)

	_, err = expandParentheses("blondýn(ka")
	assert.Error(t, err)
	_, err = expandParentheses("a((b))")
	assert.Error(t, err)
}

func TestStripMarkers(t *testing.T) {
	assert.Equal(t, "ový", stripMarkers("~ový"))
	assert.Equal(t, "pes", stripMarkers("pes*"))
	assert.Equal(t, "pes", stripMarkers("*~pes~*"))
	assert.Equal(t, "a~b*c", stripMarkers("a~b*c"))
}
