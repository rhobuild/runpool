// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package labels

// Clash is a word that has to get one profile alone, and would get the runners
// of another set too.
type Clash struct {
	With Set
	Word string // the name of a profile
	Kind Kind
}

// Kind is what the other set does with the word.
type Kind string

const (
	OtherArchitecture Kind = "other architecture" // its profile has the same name, on another architecture
	NameIsTheirLabel  Kind = "name is their label"
	LabelIsTheirName  Kind = "label is their name"
)

// Clashes gives what keeps a set from serving beside others, which a job of its
// address could reach too. Both sides find the same. One name on two machines of
// one architecture is no clash, since GitHub shares the jobs, nor is one label on
// two architectures.
func Clashes(mine Set, others []Set) []Clash {
	var clashes []Clash
	for _, other := range others {
		// Its configuration was judged before, and while that changes the former
		// set of a word serves beside the new one.
		if other.Instance != "" && other.Instance == mine.Instance {
			continue
		}
		if Fold(other.Profile) == Fold(mine.Profile) {
			if other.Architecture != mine.Architecture {
				clashes = append(clashes, Clash{other, mine.Profile, OtherArchitecture})
			}
			continue
		}
		if other.Holds([]string{mine.Profile}) {
			clashes = append(clashes, Clash{other, mine.Profile, NameIsTheirLabel})
		}
		if mine.Holds([]string{other.Profile}) {
			clashes = append(clashes, Clash{other, other.Profile, LabelIsTheirName})
		}
	}
	return clashes
}
