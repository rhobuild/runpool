// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
)

// TestACapsuleIsToldAllOfItsImage reads the order as the helper reads it.
func TestACapsuleIsToldAllOfItsImage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := newDocker()
		life(t, t.Context(), d, nil, nil)
		var told []byte
		files := make(map[string]int64)
		for archive := tar.NewReader(bytes.NewReader(d.given)); ; {
			header, err := archive.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			files["/"+header.Name] = header.Mode
			if header.Name != "runpool/order.json" {
				continue
			}
			if told, err = io.ReadAll(archive); err != nil {
				t.Fatal(err)
			}
		}
		// The helper asks a runner to end by the name of its listener, and just ends
		// one that has another name.
		want := protocol.Order{
			Version: 1, Gateway: netip.MustParseAddr("10.1.0.2"), User: "runner", Folder: "/home/runner",
			Variables: []string{"PATH=/usr/bin"}, Runner: []string{"/runpool/Runner.Listener", "run"},
			Listener: "/home/runner/bin/Runner.Listener", Cache: "/cache", Wait: 60,
		}
		if got, err := protocol.Decode(told); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("it is told %+v, %v", got, err)
		}
		if files[want.Runner[0]] != 0o755 {
			t.Errorf("the runner of the order is not in what it is given: %v", files)
		}
	})
}

func TestWhyNoRunnerStartsIsToldBeforeTheEnd(t *testing.T) {
	const began = "began said:ready routes made "
	for _, test := range []struct {
		name   string
		silent bool
		last   string
		late   time.Duration
		want   string
		word   protocol.Word
	}{
		{
			"the image lacks something", false, `{"word":"lacks","names":["the program docker"]}`, 0,
			began + "said:lacks ended removed done", protocol.Word{Word: protocol.Lacks, Names: []string{"the program docker"}},
		},
		{
			"its log comes after its end", false, `{"word":"failed","why":"a reason"}`, 9 * time.Second,
			began + "said:failed ended removed done", protocol.Word{Word: protocol.Failed, Why: "a reason"},
		},
		{
			"it was to get no credential", true, `{"word":"failed","why":"a reason"}`, 9 * time.Second,
			began + "said:failed ended removed done", protocol.Word{Word: protocol.Failed, Why: "a reason"},
		},
		{
			"its log has no end", false, `{"word":"failed","why":"a reason"}`, time.Hour,
			began + "ended removed done", protocol.Word{},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := newDocker()
				d.mute[capsuleName], d.last, d.late = 79, test.last, test.late
				events := life(t, t.Context(), d, nil, func(task *Task) { task.Silent = test.silent })
				if told(events) != test.want {
					t.Errorf("the journal tells %s", told(events))
				}
				made, _ := Find(events, Made)
				ended, ok := Find(events, Ended)
				if took := ended.At.Sub(made.At); !ok || *ended.Code != 79 || took != min(test.late, 10*time.Second) {
					t.Errorf("after %s it ended as %+v", took, ended)
				}
				for _, event := range events {
					if event.Container == capsuleName && event.Word != nil && !reflect.DeepEqual(*event.Word, test.word) {
						t.Errorf("the capsule said %+v", *event.Word)
					}
				}
			})
		})
	}
}

// TestWhatAJobWritesHasLimits: a job is root in its capsule, and writes where the
// helper does.
func TestWhatAJobWritesHasLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const mark = "what a job says"
		whole := func(size int) string { // with its end
			line := `{"word":"busy","why":"` + mark + `"}`
			return line[:len(line)-2] + strings.Repeat("x", size-1-len(line)) + `"}`
		}
		d := newDocker()
		d.says = []string{mark, `{"word":"failed","why":"` + mark + `"}`, whole(5000)}
		for range 20 {
			d.says = append(d.says, whole(4096))
		}
		// Ten minutes after the first line another time begins, and no sooner.
		d.jobTime = time.Hour / 2
		d.input = func(name, _ string) {
			for _, later := range []time.Duration{10*time.Minute - 1, 10 * time.Minute} {
				if name == capsuleName {
					time.AfterFunc(later, func() { d.say(capsuleName, whole(4096)) })
				}
			}
		}
		words := 0
		var details []string
		for _, event := range life(t, t.Context(), d, nil, nil) {
			if event.What != Said || event.Container != capsuleName {
				continue
			}
			switch {
			case event.Word == nil:
				details = append(details, event.Detail)
			case event.Word.Word == protocol.Busy:
				words++
			}
			if strings.Contains(event.Detail, mark) || event.Word != nil && event.Word.Why != "" {
				t.Errorf("the journal has the words of a job: %+v", event)
			}
		}
		// What the helper said and what the job wrote first take less than one line of
		// 4,096 bytes, so of the twenty lines 15 fit in 64 KiB.
		want := []string{
			"dropped: a line that is no word", "dropped: a word that only a capsule with no job may say",
			"dropped: 29576 bytes over the limits or in a line with no end",
		}
		if words != 1+15+1 || !reflect.DeepEqual(details, want) {
			t.Errorf("%d words, and %q", words, details)
		}
	})
}
