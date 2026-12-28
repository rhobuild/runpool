// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/engine/enginetest"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
)

// given is in all that the profile of these jobs gives, and in nothing that is told.
const given = "a-mark-of-the-profile"

func (s *stage) profile() {
	s.job.Variables = []secret.Text{secret.Hide("PATH=/opt/bin"), secret.Hide("GIVEN=" + given)}
	s.job.Files = []File{
		{Path: "/etc/a", Content: secret.Hide("\x00\xff\n" + given)},
		{Path: "/home/runner/empty"},
		{Path: "/home/runner/run", Content: secret.Hide(given), Execute: true},
	}
}

// TestACapsuleHasWhatItsProfileGives before it starts, and its container says nothing of it.
func TestACapsuleHasWhatItsProfileGives(t *testing.T) {
	var order protocol.Order
	files := map[string]string{}
	inside := func(ctx context.Context, p enginetest.Process) int {
		text, err := fs.ReadFile(p.Files, strings.TrimPrefix(protocol.Path, "/"))
		if err == nil {
			order, err = protocol.Decode(text)
		}
		for _, one := range order.Files {
			from := strings.TrimPrefix(one.From, "/")
			content, wrong := fs.ReadFile(p.Files, from)
			info, unknown := fs.Stat(p.Files, from)
			if err = errors.Join(err, wrong, unknown); err != nil {
				break
			}
			files[one.To] = fmt.Sprintf("%v %t %q", info.Mode(), one.Execute, content)
		}
		if err != nil {
			return 1
		}
		return goodCapsule(ctx, p)
	}
	play(t, nil, inside, func(t *testing.T, s *stage) {
		s.profile()
		if _, err := s.run(t, "0 after 1s"); err != nil {
			t.Fatal(err)
		}
		if got, want := order.AllVariables(), []string{"PATH=/bin", "PATH=/opt/bin", "GIVEN=" + given}; !slices.Equal(got, want) {
			t.Errorf("its variables are %q, and not %q", got, want)
		}
		if want := map[string]string{
			"/etc/a": `-rw------- false "\x00\xff\n` + given + `"`, "/home/runner/empty": `-rw------- false ""`, "/home/runner/run": `-rw------- true "` + given + `"`,
		}; !reflect.DeepEqual(files, want) {
			t.Errorf("its files are %v, and not %v", files, want)
		}
		if shown := fmt.Sprintf("%+v %+v", s.Made(), s.Left()); strings.Contains(shown, given) || strings.Contains(shown, "/opt/bin") {
			t.Errorf("the engine shows of it %s", shown)
		}
	})
}

// TestAStartThatFailsTellsNothingOfItsProfile.
func TestAStartThatFailsTellsNothingOfItsProfile(t *testing.T) {
	for _, call := range []enginetest.Call{enginetest.Create, enginetest.Copy, enginetest.Start} {
		play(t, nil, nil, func(t *testing.T, s *stage) {
			s.profile()
			s.Break(call, enginetest.Always(errors.New("a planted error")))
			_, err := s.run(t, "0 after 1s")
			if err == nil || strings.Contains(fmt.Sprint(err, s.trouble), given) {
				t.Errorf("with no %s it says %v and %q", call, err, s.trouble)
			}
		})
	}
	play(t, nil, nil, func(t *testing.T, s *stage) {
		s.profile()
		s.job.Variables[1] = secret.Hide(given) // which is no variable
		if _, err := s.run(t, "0 after 1s"); err == nil || strings.Contains(fmt.Sprint(err, s.trouble), given) || s.Calls(enginetest.Start) != 0 {
			t.Errorf("with a wrong variable it says %v and %q", err, s.trouble)
		}
	})
}

// TestAJobThatIsPrintedShowsNothingOfItsProfile, by itself or in a value that hides it.
func TestAJobThatIsPrintedShowsNothingOfItsProfile(t *testing.T) {
	play(t, nil, nil, func(t *testing.T, s *stage) {
		s.profile()
		inside := struct{ job Job }{s.job}
		document, err := json.Marshal(s.job)
		if err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		slog.New(slog.NewTextHandler(&log, nil)).Info("a job", "job", s.job)
		slog.New(slog.NewJSONHandler(&log, nil)).Info("a job", "job", s.job)
		for _, shown := range []string{
			fmt.Sprintf("%v %+v %#v", s.job, s.job, s.job), fmt.Sprintf("%v %+v %#v", inside, inside, inside), string(document), log.String(),
		} {
			if strings.Contains(shown, given) || !strings.Contains(shown, "/home/runner/empty") {
				t.Errorf("it is printed as %s", shown)
			}
		}
	})
}
