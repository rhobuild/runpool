// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

// Remark is what is told of a line that is not given on. It is a number, so
// that nothing that a job writes reaches the log of the controller by it.
type Remark int

const (
	// NoWord is a line that is no word.
	NoWord Remark = iota + 1
	// UnknownWord is a word that this controller does not know.
	UnknownWord
	// LateWord is one that means nothing once a job may be the one who says it.
	LateWord
)

func (r Remark) String() string {
	switch r {
	case NoWord:
		return "a line that is no word"
	case UnknownWord:
		return "a word that is not known"
	case LateWord:
		return "a word that only a capsule with no job may say"
	}
	return "a remark with no name"
}

// Ear gives what the words of one capsule mean. A job is root in its capsule
// and can write where the helper does, so no line that may be a job's says more
// than that the runner is busy, which is then true.
type Ear struct {
	word   func(Word)
	remark func(Remark)
	begun  bool // a job may be the one who speaks
	told   map[Remark]bool
}

// NewEar listens to a capsule. begun says that its credential may have been sent
// already, as when a controller starts again beside it. word gets busy each time
// that it is said, and a job may say it without end.
func NewEar(begun bool, word func(Word), remark func(Remark)) *Ear {
	return &Ear{begun: begun, word: word, remark: remark, told: map[Remark]bool{}}
}

// Line takes one whole line. Lines come one at a time.
func (e *Ear) Line(line []byte) {
	word, err := Hear(line)
	if err != nil {
		e.tell(NoWord) // The error has text of the line.
		return
	}
	switch word.Word {
	case Busy:
		e.word(Word{Word: Busy}) // The other fields may be a job's.
	case Ready, Lacks, Failed:
		if e.begun {
			if word.Word != Ready { // A log that is read again has the helper's own.
				e.tell(LateWord)
			}
			return
		}
		e.begun = word.Word == Ready
		e.word(word)
	default:
		e.tell(UnknownWord)
	}
}

// tell gives each remark once, however often a job makes it true.
func (e *Ear) tell(remark Remark) {
	if !e.told[remark] {
		e.told[remark] = true
		e.remark(remark)
	}
}
