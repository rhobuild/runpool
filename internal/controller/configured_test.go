// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/state"
	"github.com/rhobuild/runpool/v2/internal/state/statetest"
)

// TestWhatIsWrongInTheConfiguration is told beside what the state says, and a profile once, whoever
// finds it.
func TestWhatIsWrongInTheConfiguration(t *testing.T) {
	t.Parallel()
	has := state.Engine{Name: "docker", Capacity: state.Resources{NanoCPUs: 4e9, MemoryBytes: 8 << 30}}
	file := config.File{Reserve: config.Reserve{CPU: 1e9, Memory: 1 << 30}, Profiles: []config.Profile{
		{Name: "small", CPU: 3e9, Memory: 7 << 30}, {Name: "large", CPU: 3e9 + 1, Memory: 1 << 30}}}
	fits, lacks := make([]config.Files, 2), []config.Files{{Err: errors.New("no such\nfile")}, {}}
	row := Attention{Code: configInvalid, About: "Large", Message: "what its controller found"}
	for name, c := range map[string]struct {
		now   Configured
		on    state.Engine
		told  []Attention
		wants []string // the first of them, by whom it is about and a part of what it says
	}{
		"it is refused":               {Configured{Path: "/config.yaml", Refused: errors.New("line 1")}, has, nil, []string{"/config.yaml", "line 1"}},
		"a profile never fits":        {Configured{File: &file, Files: fits}, has, nil, []string{"large", "it takes 3.000000001 processors, and jobs may have 3"}},
		"its controller found it too": {Configured{File: &file, Files: fits}, has, []Attention{row}, []string{"Large", row.Message}},
		"a file is wrong":             {Configured{File: &file, Files: lacks}, state.Engine{}, nil, []string{"small", "no such; file"}},
	} {
		have := c.now.Attention(slices.Clone(c.told), c.on)
		if len(have) != 1 || have[0].Code != configInvalid || have[0].About != c.wants[0] || !strings.Contains(have[0].Message, c.wants[1]) {
			t.Errorf("%s: it tells %+v; want that of %q alone", name, have, c.wants)
		}
	}
}

// TestASwapThatNobodyReadIsNotNone: a machine whose swap is not known gives no job to a profile that needs to
// know it, and whoever asks hears that, as from the controller, and not that there is none.
func TestASwapThatNobodyReadIsNotNone(t *testing.T) {
	t.Parallel()
	play(t, nil, func(s *stand) {
		f := s.asked()
		f.Reserve.Swap = gib
		parts := s.parts(f)
		parts.Proc = fstest.MapFS{}
		p := s.run(parts)
		s.pass(time.Minute)
		const why = "the reserve asks for swap, and how much this machine has could not be read: "
		told, row := Configured{File: f, Files: parts.Files}.Attention(nil, s.host().Engine), s.sets()[0].ErrorInfo
		if len(told) != 1 || !strings.Contains(told[0].Message, why) || !strings.Contains(row.Message, why) {
			s.Errorf("it tells %+v, and the controller wrote %+v; want %q in both", told, row, why)
		}
		p.leaves()
	})
}

// TestAReadingThatFailsSaysWhyOnce, since each thing that needs a person is one line. All that is read after the
// disk failed fails too, and says only that the reading is over.
func TestAReadingThatFailsSaysWhyOnce(t *testing.T) {
	t.Parallel()
	s, errDisk := statetest.New(t), errors.New("the disk failed")
	s.Break(statetest.Statements, statetest.Times(1, errDisk).After(1))
	err := s.View(t.Context(), func(v *state.View) error { _, err := See(v); return err })
	if !errors.Is(err, errDisk) || strings.Contains(err.Error(), "\n") {
		t.Errorf("it says %v", err)
	}
}
