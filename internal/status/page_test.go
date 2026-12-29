// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package status

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// shown gives the page, and all its words with one space between them, wherever its lines end.
func shown(t *testing.T, k Known) (page, words string) {
	t.Helper()
	now := at.Add(3 * time.Hour)
	var text bytes.Buffer
	if err := Of(k, now).WritePage(&text, now); err != nil {
		t.Fatal(err)
	}
	return text.String(), strings.Join(strings.Fields(text.String()), " ")
}

// lacks gives those of these texts that do not come one after the other.
func lacks(words string, all ...string) (not []string) {
	for _, one := range all {
		if _, after, is := strings.Cut(words, one); is {
			words = after
		} else {
			not = append(not, one)
		}
	}
	return not
}

// TestThePageBeginsWithWhatNeedsAPerson, with what to do about it: under the last jobs nobody would see it. All
// of it is read on a terminal of 80 columns.
func TestThePageBeginsWithWhatNeedsAPerson(t *testing.T) {
	k := busy(t)
	k.Attention[0].Message = strings.Repeat("a long text ", 20) + "of a disk"
	k.History = slices.Repeat(k.History, LastJobs)
	page, words := shown(t, k)
	if not := lacks(words, "disk_low", "a long text of a disk", controller.ToDo("disk_low"), "session_down: "+target.URL, controller.ToDo("session_down"),
		"running", "b7f3c1d2", "docker 29.10.1", "8GiB for the runners", target.URL, "linux 3 hours ago", "linux-1", "java:21", "2026-12-25",
		"50 of 7", "acme/app: test (run 7)", "asked for [linux], got linux"); not != nil {
		t.Errorf("it does not say %q in its place:\n%s", not, page)
	}
	for line := range strings.Lines(page) {
		if utf8.RuneCountInString(line) > 81 && len(strings.Fields(line)) > 1 {
			t.Errorf("this line has more than 80 columns: %q", line)
		}
	}
	k.Attention = nil
	if page, _ := shown(t, k); !strings.HasPrefix(page, "Nothing needs a person.\n") {
		t.Errorf("on a machine that is well it begins with %.80q", page)
	}
}

// TestThePageSaysHowTheMachineIs: whoever has something broken goes by each of these words, on whether jobs
// begin, on what has room for them and on what is wrong.
func TestThePageSaysHowTheMachineIs(t *testing.T) {
	broken, well, stopped := busy(t), busy(t), busy(t)
	broken.Seen.Host.IsolationFailures = []string{"host_hears_no_job"}
	missing := state.ErrorInfo{Code: "image_missing", Message: "404", Since: at}
	broken.Seen.Images = []state.Image{{Reference: "java:21", State: state.ImageCurrent, RunnerVersion: "2.339.1", RunnerEOLAt: at, ErrorInfo: missing}, {Reference: "java:21", State: state.ImagePrevious}}
	well.Attention, well.Seen.Host.Admission = nil, state.Admission{State: state.AdmissionOpen, ChangedAt: at}
	well.Seen.Images = []state.Image{{Reference: "java:21", State: state.ImageCurrent, RunnerVersion: "2.339.1", RunnerEOLAt: at.AddDate(0, 0, 30)}}
	stopped.Running, stopped.Seen.Host.Admission = false, well.Seen.Host.Admission
	larger := file
	larger.Reserve.Memory = 100 << 30
	stopped.Config.File = &larger
	for name, tc := range map[string]struct {
		of   Known
		says []string
	}{
		"broken": {broken, []string{"session_down: https://github.com/acme 503 Since 2026-12-25 15:00 UTC (3 hours ago)",
			"New jobs do not begin here: disk_low since 2026-12-25 15:00 UTC (3 hours ago): as told above", "Warning: /config.yaml: it is old",
			"Checked 2026-12-25 15:00 UTC (3 hours ago), and these do not hold: host_hears_no_job", "7GiB free of 16GiB, with 8GiB for the runners here and 1GiB in reserve",
			"they cannot be measured: no such disk", "no room for more", "github_failing since 2026-12-25 15:00 UTC (3 hours ago): 503", "builders no profile serves it yet",
			"has a job since 2026-12-25 15:00 UTC", "Runpool stopped its runner: timeout", "the one for new jobs, and none begins in it for as long as this is wrong: image_missing",
			"GitHub gives no jobs to its runner 2.339.1 since 2026-12-25", "image_missing since 2026-12-25 15:00 UTC (3 hours ago): 404", "the one to go back to", "2026-12-25 15:00 succeeded acme/app"}},
		"well": {well, []string{"New jobs begin here since 2026-12-25 15:00 UTC", "nothing got out of its networks or over its limits. It rests on the form of the networks alone for IPv6",
			"the one for new jobs of the profiles java GitHub gives jobs to its runner 2.339.1 until 2027-01-24 (in 29 days)"}},
		"stopped": {stopped, []string{"Seen alive 2026-12-25 15:00 UTC (3 hours ago). What follows is as it was then", "New jobs do not begin while no controller runs", "Memory 0B free of 16GiB"}},
	} {
		if page, words := shown(t, tc.of); lacks(words, tc.says...) != nil {
			t.Errorf("%s: it does not say %q in its place:\n%s", name, lacks(words, tc.says...), page)
		}
	}
}

// TestNoneIsCalledWhatItIs: whoever reads "none" or an old version has to know what he runs, and a check
// that found nothing is no proof.
func TestNoneIsCalledWhatItIs(t *testing.T) {
	k := busy(t)
	k.Supported, k.Floor = false, "29.10.9"
	k.Seen.Host.Admission = state.Admission{State: state.AdmissionOpen, ChangedAt: at}
	page, words := shown(t, k)
	if not := lacks(words, "docker 29.10.1, not supported", "29.10.9", "none: a job is as strong as root on this machine",
		"Checked 2026-12-25 15:00 UTC (3 hours ago) with docker 29.10.1"); not != nil || strings.Contains(words, "prove") {
		t.Errorf("it does not say %q, or calls something proved:\n%s", not, page)
	}
}

// TestAnUnknownNumberIsAWord: a 0 that nobody counted reads as a machine with no room, or with no jobs.
func TestAnUnknownNumberIsAWord(t *testing.T) {
	page, words := shown(t, bare())
	if not := lacks(words, "Seen alive not yet", "Config /config.yaml is refused", "Engine not known", "Isolation not checked", "Processors not known", "Memory not known", "Swap not known", "Disks not measured",
		"jobs from GitHub not known", "room for more not known", "its runner is not known"); not != nil || strings.Contains(page, "0001") {
		t.Errorf("it does not say %q, or gives a time that nobody wrote:\n%s", not, page)
	}
	k := busy(t)
	k.Config = refused
	if _, words := shown(t, k); !strings.Contains(words, "a reserve that is not known") {
		t.Errorf("with a configuration that is refused nobody knows the reserve, and it says %q", words)
	}
}

// TestATextOfGitHubMovesNoCursor: whoever writes a workflow names its jobs, and would write over what needs a
// person, or a line that looks like one of Runpool.
func TestATextOfGitHubMovesNoCursor(t *testing.T) {
	k, forged := busy(t), "Nothing needs a person."
	hostile := state.Job{Repository: "acme/app", Name: "a\x1b[2J\x1b[H\r\n" + forged + "\n\t\u009b2J\u202e\xff ñ", RunID: 7, Labels: []string{"linux\n" + forged}, Result: "failed\n" + forged}
	k.History[0].Job, k.Seen.Runners[0].Job = hostile, hostile
	k.Seen.Images[0].Reference = "java\n" + forged
	page, _ := shown(t, k)
	for line := range strings.Lines(page) {
		if strings.HasPrefix(line, forged) || strings.ContainsFunc(strings.TrimSuffix(line, "\n"), func(r rune) bool { return !unicode.IsPrint(r) }) || !utf8.ValidString(line) {
			t.Errorf("a job wrote this line, or a terminal obeys it: %q", line)
		}
	}
	// Where a line is full the page begins another one, and a name may be as long as it takes.
	const own = "Runpool stopped its runner: none"
	hostile.Name = strings.Repeat("a", 60) + " " + own
	k.History[0].Job, k.Seen.Runners[0].Job = hostile, hostile
	long, _ := shown(t, k)
	for line := range strings.Lines(long) {
		if at := strings.TrimSuffix(line, strings.TrimLeft(line, " ")); (len(at) == 4 || len(at) == 20) && strings.HasPrefix(line[len(at):], own) {
			t.Errorf("a job wrote this line where one of Runpool begins: %q", line)
		}
	}
	if !strings.Contains(page, "ñ") {
		t.Error("a name that a person can read is not there as it is")
	}
}
