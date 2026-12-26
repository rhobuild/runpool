// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package faults

const (
	scaleSets       = "internal/state/sets.go"
	setWords        = "internal/state/words.go"
	cutList         = "TestAListThatIsCutEndsItsChange"
	rowFirst        = "TestTheRowIsThereBeforeTheSet"
	renamedSet      = "TestARenameIsTheSameSet"
	nameOnce        = "TestANameIsNeverGivenTwice"
	noNumber        = "TestAPlaceWithNoNumberHasNoSet"
	noSetNumber     = "TestASetWithNoNumberDoesNotServe"
	servesAgain     = "TestARefusedSetServesAgain"
	setTroubleSince = "TestATroubleOfASetKeepsItsBeginning"
	troubleStays    = "TestATroubleMovesNoSet"
	setSteps        = "TestAStepOfASetOutOfItsPlaceChangesNothing"
	noContact       = "TestANumberIsNoContact"
	startsInARow    = "TestTheStartsThatFailInARowAreCounted"
	setSaysWhy      = "TestASetIsNotRefusedOrTroubledWithNoCode"
	wordOrder       = "TestWordsInAnotherOrderAreTheSameSet"
	setsChange      = "TestTwoSetsServeWhileTheWordsChange"
	wordsAsked      = "TestTheWordsOfASetSayWhenTheyWereAsked"
)

func init() { List = append(List, keptSets...) }

// keptSets is what would lose a scale set that GitHub has, make one twice, or tell
// something else of it than what is so.
var keptSets = []Fault{
	{
		Name: "a list of scale sets that was cut is told as if there were none",
		File: scaleSets,
		Old: `rows, err := v.q.Sets(v.ctx)
	if err != nil {
		return nil, err`,
		New: `rows, err := v.q.Sets(v.ctx)
	if err != nil {
		return nil, nil`,
		Test: cutList,
	},
	{
		Name: "a scale set that is there already is made once more",
		File: scaleSets,
		Old: `if errors.Is(err, sql.ErrNoRows) {
		row, err = tx.nextSet(n, others)`,
		New: `if err == nil || errors.Is(err, sql.ErrNoRows) {
		row, err = tx.nextSet(n, others)`,
		Test: rowFirst,
	},
	{
		Name: "a renamed repository keeps its former address",
		File: scaleSets,
		Old:  "row.URL, row.GroupName = n.Place.URL, n.Group.Name",
		New: `row.GroupName = n.Group.Name
	if row.URL == "" {
		row.URL = n.Place.URL
	}`,
		Test: renamedSet,
	},
	{
		Name: "a renamed group keeps its former name",
		File: scaleSets,
		Old:  "row.URL, row.GroupName = n.Place.URL, n.Group.Name",
		New: `row.URL = n.Place.URL
	if row.GroupName == "" {
		row.GroupName = n.Group.Name
	}`,
		Test: renamedSet,
	},
	{
		Name: "a scale set gets the name of one that is gone",
		File: scaleSets,
		Old:  "if name.Number, err = tx.q.NextSet(tx.ctx); err != nil {",
		New: `all, err := tx.q.Sets(tx.ctx)
	if name.Number = int64(len(all) + 1); err != nil {`,
		Test: nameOnce,
	},
	{
		Name: "a place with no number gets a scale set",
		File: scaleSets,
		Old:  `if n.Place.Number == "" {`,
		New:  `if n.Place.Number == "" && n.Place.Server == "" {`,
		Test: noNumber,
	},
	{
		Name: "a scale set serves with no number",
		File: scaleSets,
		Old:  "if number < 1 {",
		New:  "if number < 0 {",
		Test: noSetNumber,
	},
	{
		Name: "a scale set that serves again is told with why it was refused",
		File: scaleSets,
		Old: `row.State = string(SetServing)
			giveSetTrouble(row, Trouble{})`,
		New:  "row.State = string(SetServing)",
		Test: servesAgain,
	},
	{
		Name: "a refused scale set never serves again",
		File: scaleSets,
		Old: `			giveSetTrouble(row, Trouble{})
		}
		return nil
	}, SetWanted, SetServing, SetRefused)`,
		New: `			giveSetTrouble(row, Trouble{})
		}
		return nil
	}, SetWanted, SetServing)`,
		Test: servesAgain,
	},
	{
		Name: "another number of a scale set hides what is wrong with it",
		File: scaleSets,
		Old:  "if SetState(row.State) != SetServing {",
		New:  `if row.State != "" {`,
		Test: setTroubleSince,
	},
	{
		Name: "a refused scale set goes on serving",
		File: scaleSets,
		Old: `row.State = string(SetRefused)
		return tx.troubleSet(row, code, text)`,
		New:  "return tx.troubleSet(row, code, text)",
		Test: servesAgain,
	},
	{
		Name: "a trouble closes the scale set that has it",
		File: scaleSets,
		Old: `return tx.troubleSet(row, code, text)
	}, SetWanted, SetServing, SetLeaving)`,
		New: `row.State = string(SetRefused)
		return tx.troubleSet(row, code, text)
	}, SetWanted, SetServing, SetLeaving)`,
		Test: troubleStays,
	},
	{
		Name: "a trouble takes the place of why a scale set was refused",
		File: scaleSets,
		Old: `return tx.troubleSet(row, code, text)
	}, SetWanted, SetServing, SetLeaving)`,
		New: `return tx.troubleSet(row, code, text)
	}, SetWanted, SetServing, SetLeaving, SetRefused)`,
		Test: setSteps,
	},
	{
		Name: "a scale set that leaves is told with what was wrong before",
		File: scaleSets,
		Old: `row.State = string(SetLeaving)
		giveSetTrouble(row, Trouble{})`,
		New:  "row.State = string(SetLeaving)",
		Test: setTroubleSince,
	},
	{
		Name: "the row of a scale set that serves can be deleted",
		File: scaleSets,
		Old:  "tx.set(id, SetLeaving)",
		New:  "tx.set(id)",
		Test: setSteps,
	},
	{
		Name: "every scale set is forgotten once one is deleted",
		File: scaleSets,
		Old:  "return tx.q.DeleteSet(tx.ctx, id)",
		New: `all, err := tx.q.Sets(tx.ctx)
	for _, row := range all {
		err = errors.Join(err, tx.q.DeleteSet(tx.ctx, row.ID))
	}
	return err`,
		Test: setsChange,
	},
	{
		Name: "a number that no message brought is taken for a contact",
		File: scaleSets,
		Old:  "row.Assigned, row.AssignedAt = int64(assigned), stamp(tx.now)",
		New:  "row.Assigned, row.AssignedAt, row.ContactAt = int64(assigned), stamp(tx.now), stamp(tx.now)",
		Test: noContact,
	},
	{
		Name: "the next start of a scale set does not wait",
		File: scaleSets,
		Old:  "stamp(tx.now.Add(wait))",
		New:  "stamp(tx.now)",
		Test: startsInARow,
	},
	{
		Name: "the failures of a scale set are counted past a start that worked",
		File: scaleSets,
		Old:  "row.Failures, row.NotBefore = 0, 0",
		New:  "row.NotBefore = 0",
		Test: startsInARow,
	},
	{
		Name: "a refused step of a scale set writes all the same",
		File: scaleSets,
		Old: `if err := change(&row); err != nil {
		return err
	}
	return tx.saveSet(row)`,
		New:  "return errors.Join(change(&row), tx.saveSet(row))",
		Test: setSaysWhy,
	},
	{
		Name: "a trouble of a scale set begins each time that it is told",
		File: scaleSets,
		Old:  "troubleOfSet(*row), tx.now)",
		New:  "Trouble{}, tx.now)",
		Test: setTroubleSince,
	},
	{
		Name: "the labels of a scale set are in the order of the file",
		File: setWords,
		Old:  "cmp.Compare(labels.Fold(a), labels.Fold(b))",
		New:  "cmp.Compare(0, 0)",
		Test: wordOrder,
	},
	{
		Name: "the capitals of a label give it another place",
		File: setWords,
		Old:  "cmp.Compare(labels.Fold(a), labels.Fold(b))",
		New:  "cmp.Compare(a, b)",
		Test: wordOrder,
	},
	{
		Name: "a scale set is made with its labels in other capitals",
		File: setWords,
		Old:  "	slices.SortStableFunc(others,",
		New: `	for i := range others {
		others[i] = labels.Fold(others[i])
	}
	slices.SortStableFunc(others,`,
		Test: wordOrder,
	},
	{
		Name: "a label that is written twice makes another scale set",
		File: setWords,
		Old:  "return labels.Fold(a) == labels.Fold(b)",
		New:  "return a == b",
		Test: wordOrder,
	},
	{
		Name: "the name of a profile among its labels makes another scale set",
		File: setWords,
		Old:  "labels.Fold(word) == labels.Fold(profile)",
		New:  "word == profile",
		Test: wordOrder,
	},
	{
		Name: "the labels of the configuration change under their owner",
		File: setWords,
		Old:  "slices.Clone(words)",
		New:  "words",
		Test: wordOrder,
	},
	{
		Name: "a scale set keeps every word that a job had",
		File: setWords,
		Old:  "for _, label := range s.Labels {",
		New: `for _, word := range words {
			asked[word] = tx.now
		}
		for _, label := range s.Labels {`,
		Test: wordsAsked,
	},
	{
		Name: "a job in other capitals asks for no label",
		File: setWords,
		Old:  "labels.Fold(word) == labels.Fold(label.Name)",
		New:  "word == label.Name",
		Test: wordsAsked,
	},
	{
		Name: "a label that is asked for hides when the others were",
		File: setWords,
		Old:  "if !label.AskedAt.IsZero() {",
		New:  "if label.AskedAt.Equal(tx.now) {",
		Test: wordsAsked,
	},
}
