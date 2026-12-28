// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

import (
	"reflect"
	"testing"
)

// heard is what an ear gives of some lines.
type heard struct {
	words   []Word
	remarks []Remark
}

func hear(begun bool, lines ...string) (h heard) {
	ear := NewEar(begun, func(w Word) { h.words = append(h.words, w) }, func(r Remark) { h.remarks = append(h.remarks, r) })
	for _, line := range lines {
		ear.Line([]byte(line))
	}
	return h
}

// TestAJobCannotSpeakForTheHelper: only a word that is true whoever says it is
// given on once a job may be there.
func TestAJobCannotSpeakForTheHelper(t *testing.T) {
	const ready = `{"word":"ready","runner":"2.339.1"}`
	job := []string{`{"word":"lacks","names":["a"]}`, `{"word":"failed","why":"a"}`, ready, `{"word":"busy"}`}
	for _, test := range []struct {
		name string
		got  heard
		want []Word
	}{
		{"after ready", hear(false, append([]string{ready}, job...)...), []Word{{Word: Ready, Runner: "2.339.1"}, {Word: Busy}}},
		{"after the credential was sent", hear(true, job...), []Word{{Word: Busy}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if !reflect.DeepEqual(test.got, heard{test.want, []Remark{LateWord}}) {
				t.Errorf("it gives %+v", test.got)
			}
		})
	}
}

// TestALogThatIsReadAgainTellsNothing: after a gap it is asked for from its
// start, and what the helper said comes a second time.
func TestALogThatIsReadAgainTellsNothing(t *testing.T) {
	const ready, busy = `{"word":"ready","runner":"2.339.1"}`, `{"word":"busy"}`
	want := heard{words: []Word{{Word: Ready, Runner: "2.339.1"}, {Word: Busy}, {Word: Busy}}}
	if got := hear(false, ready, busy, ready, busy); !reflect.DeepEqual(got, want) {
		t.Errorf("it gives %+v", got)
	}
}

// TestWhatAJobWritesIsNotGivenOn, and each kind of it is told once, or a job would fill the
// log of the controller.
func TestWhatAJobWritesIsNotGivenOn(t *testing.T) {
	const mark = "a-mark"
	rest := `"runner":"` + mark + `","names":["` + mark + `"],"why":"` + mark + `"}`
	lines := []string{mark, `{"word":"` + mark + `"}`, `{"word":"failed",` + rest, `{"word":"ready",` + rest}
	got := hear(true, append(append(lines, lines...), `{"word":"busy",`+rest)...)
	if !reflect.DeepEqual(got, heard{[]Word{{Word: Busy}}, []Remark{NoWord, UnknownWord, LateWord}}) {
		t.Errorf("it gives %+v", got)
	}
}
