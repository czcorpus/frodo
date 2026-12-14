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
	"sort"
	"strings"

	"github.com/czcorpus/cnc-gokit/util"
)

const (
	POSOrder    = "NAPCVDRJTI"
	GenderOrder = "MIBFN"
	AspectOrder = "PIB"
)

func posSort(item1 LexKey, item2 LexKey) bool {
	orderIndex1 := util.Ternary(item1.Pos == PosDTIJCR, 5, strings.Index(POSOrder, item1.Pos))
	orderIndex2 := util.Ternary(item2.Pos == PosDTIJCR, 5, strings.Index(POSOrder, item2.Pos))
	if orderIndex1 == -1 {
		orderIndex1 = len(POSOrder)
	}
	if orderIndex2 == -1 {
		orderIndex2 = len(POSOrder)
	}
	return orderIndex1 < orderIndex2
}

func morphologySort(item1 LexKey, item2 LexKey) bool {
	var orderMap, orderData1, orderData2 string
	if item1.Pos == "N" && item2.Pos == "N" {
		// order by gender if both items are nouns
		orderMap, orderData1, orderData2 = GenderOrder, item1.Gender, item2.Gender
	} else if item1.Pos == "V" && item2.Pos == "V" {
		// order by aspect if both items are verbs
		orderMap, orderData1, orderData2 = AspectOrder, item1.Aspect, item2.Aspect
	} else {
		// order by PoS for other items
		return posSort(item1, item2)
	}
	orderIndex1 := strings.Index(orderMap, orderData1)
	orderIndex2 := strings.Index(orderMap, orderData2)
	if orderIndex1 == -1 {
		orderIndex1 = len(orderMap)
	}
	if orderIndex2 == -1 {
		orderIndex2 = len(orderMap)
	}
	return orderIndex1 < orderIndex2
}

// variantSourceID returns the first item of the variant's own source,
// an empty item is returned if the source data are missing
func variantSourceID(item LexItem) LexID {
	if ids := item.Sources[item.VariantSource]; len(ids) > 0 {
		return ids[0]
	}
	return LexID{}
}

// sortVariants sorts variants by PoS, group order in their variant source, lemma and homonym number,
// deferred variants come last
func sortVariants(data []LexItem) []LexItem {
	sort.SliceStable(data, func(i, j int) bool {
		if data[i].IsDeferred != data[j].IsDeferred {
			return !data[i].IsDeferred
		}
		if data[i].Key.Pos != data[j].Key.Pos {
			return posSort(data[i].Key, data[j].Key)
		}
		id1, id2 := variantSourceID(data[i]), variantSourceID(data[j])
		if id1.GroupOrder != id2.GroupOrder {
			return id1.GroupOrder < id2.GroupOrder
		}
		if data[i].Key.Lemma == data[j].Key.Lemma {
			return id1.Homonym < id2.Homonym
		}
		return data[i].Key.Lemma < data[j].Key.Lemma
	})

	return data
}
