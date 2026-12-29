// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package status

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/controller"
	"github.com/rhobuild/runpool/v2/internal/migration"
	"github.com/rhobuild/runpool/v2/internal/state"
)

var (
	at     = time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
	wrong  = state.ErrorInfo{Code: "github_failing", Message: "503", Since: at}
	target = state.Target{URL: "https://github.com/acme"}
	size   = state.Resources{NanoCPUs: 1e9, MemoryBytes: 2 << 30}
	file   = config.File{Reserve: config.Reserve{CPU: 1e9, Memory: 1 << 30}, Warnings: document.Problems{{Place: document.Place{File: "/config.yaml"}, What: "it is old"}},
		Profiles: []config.Profile{{Name: "linux", CPU: 1e9, Memory: 2 << 30}, {Name: "java", CPU: 1e9, Memory: 1 << 30, Image: "java:21"}}}
	refused = controller.Configured{Path: "/config.yaml", Refused: errors.Join(&migration.Refusal{Found: "a store of 1.x"},
		document.Problems{{Place: document.Place{File: "/config.yaml"}, Field: "isolation", What: "it is wrong"}, {Place: document.Place{File: "/config.yaml"}, What: "and so is this"}})}
)

// words gives what a column of the state may say, by its rule in the newest form that has it. SQLite refuses
// any other word there, so no state is in a document that is not among them.
func words[Word ~string](t *testing.T, rule string) (all []Word) {
	t.Helper()
	forms, err := filepath.Glob("../state/forms/*.sql")
	for _, form := range forms {
		text, unread := os.ReadFile(form)
		err = errors.Join(err, unread)
		if says := regexp.MustCompile(`CONSTRAINT ` + rule + `\s+CHECK \(\w+ IN \('([^)]*)'\)\)`).FindSubmatch(text); says != nil {
			all = nil
			for one := range strings.SplitSeq(string(says[1]), "', '") {
				all = append(all, Word(one))
			}
		}
	}
	if err != nil || len(all) == 0 {
		t.Fatalf("the rule %s has the words %q: %v", rule, all, err)
	}
	return all
}

// busy is a machine on which everything has all that it may have, in each of its states. Its check found nothing.
func busy(t *testing.T) Known {
	t.Helper()
	var sets []state.ScaleSet
	var retired int64 // has all the runners
	for i, is := range words[state.ScaleSetState](t, "scale_sets_state") {
		sets = append(sets, state.ScaleSet{ID: int64(i + 1), GitHubID: 8, Name: "linux.x64.b7f3c1d2-1", Target: target, RunnerGroup: state.RunnerGroup{Name: "Default"}, Profile: "Linux",
			Labels: []state.Label{{Name: "linux", LastRequestedAt: at}}, State: is, ErrorInfo: wrong, AssignedJobsCountedAt: at, LastContactAt: at})
		if is == state.ScaleSetRetired {
			retired = sets[i].ID
		}
	}
	code := 0
	runner := state.Runner{Name: "linux-1", Purpose: state.ForJob, ScaleSetID: retired, Profile: "linux", Size: size, State: state.RunnerRemoved, CreatedAt: at,
		FirstBusyAt: at, FinishedAt: at, ExitCode: &code, StopReason: "timeout", Job: state.Job{Repository: "acme/app", Name: "test", RunID: 7, Labels: []string{"linux"}, Result: "succeeded"}}
	k := Known{Version: "2.0.0", Config: controller.Configured{Path: "/config.yaml", File: &file}, Instance: "b7f3c1d2", Running: true,
		Attention: []controller.Attention{{Code: "disk_low", Message: "it is low"}, {Code: "session_down", About: target.URL, Message: "503", Since: at}},
		Volumes:   []state.Volume{{Name: "cache-1", Target: target, RunnerID: 3, LastUsedAt: at}}, History: []state.Runner{runner}, Total: 7, Floor: "29.10.1", Supported: true,
		Seen: &controller.Seen{Sets: sets, Host: state.Host{
			Engine: state.Engine{Name: "docker", Version: "29.10.1", Capacity: state.Resources{NanoCPUs: 5e9, MemoryBytes: 16 << 30}},
			Disks:  []state.Disk{{Holds: []string{"state"}, FreeBytes: 9}}, DisksMeasuredAt: at, DisksError: "no such disk", DisksErrorSince: at,
			CheckedIsolationMode: "none", IsolationCheckedAt: at, IsolationUnheard: []string{"IPv6"},
			Admission: state.Admission{State: state.AdmissionClosed, Code: "disk_low", Message: "it is low", ChangedAt: at}, UnservedTargets: []state.UnservedTarget{{URL: target.URL, RunnerGroup: "builders", ErrorInfo: wrong}}},
			Loops: []state.Loop{{Name: state.LoopCount, LastHeartbeatAt: at, Error: "503", ErrorSince: at}}}}
	for i, is := range words[state.RunnerState](t, "runners_state") {
		runner.ID, runner.State = int64(i+1), is
		k.Seen.Runners = append(k.Seen.Runners, runner)
	}
	for _, is := range words[state.ImageState](t, "runner_images_state") {
		for _, says := range words[state.EOLSource](t, "runner_images_runner_eol_source") {
			k.Seen.Images = append(k.Seen.Images, state.Image{Reference: "java:21", Digest: "sha256:1", State: is, ErrorInfo: wrong, RunnerVersion: "2.339.1", RunnerEOLAt: at, RunnerEOLSource: says})
		}
	}
	return k
}

// bare is a machine whose controller wrote only that everything began, with a configuration that is refused.
func bare() Known {
	return Known{Config: refused, Instance: "b7f3c1d2", Volumes: []state.Volume{{Name: "cache-1", Target: target, LastUsedAt: at}}, Seen: &controller.Seen{
		Host:    state.Host{Admission: state.Admission{State: state.AdmissionUnknown}, UnservedTargets: []state.UnservedTarget{{URL: target.URL, ErrorInfo: wrong}}},
		Loops:   []state.Loop{{Name: state.LoopCount}},
		Images:  []state.Image{{Reference: "java:21", Digest: "sha256:1", State: state.ImageCandidate}},
		Sets:    []state.ScaleSet{{ID: 1, Name: "linux.x64.b7f3c1d2-1", Target: target, Profile: "linux", Labels: []state.Label{{Name: "linux"}}, State: state.ScaleSetCreating}},
		Runners: []state.Runner{{ID: 1, Name: "linux-1", Purpose: state.ForProbe, Profile: "linux", State: state.RunnerCreating, CreatedAt: at}},
	}}
}

func written(t *testing.T, k Known) string {
	t.Helper()
	var text bytes.Buffer
	if err := Of(k, at.In(time.FixedZone("here", 3600))).WriteJSON(&text); err != nil {
		t.Fatal(err)
	}
	return text.String()
}

// closes has a schema refuse a field that it does not name, and says of an object whether each field that it
// names is always there. What is published refuses none, or one that comes later would break its readers.
func closes(t *testing.T, in any) {
	t.Helper()
	switch in := in.(type) {
	case []any:
		for _, one := range in {
			closes(t, one)
		}
	case map[string]any:
		if fields, is := in["properties"].(map[string]any); is && in["type"] != nil {
			always, _ := in["required"].([]any)
			for name := range fields {
				if !slices.Contains(always, any(name)) {
					t.Errorf("the schema does not say that %s is always there", name)
				}
			}
			in["additionalProperties"] = false
		}
		for one := range maps.Values(in) {
			closes(t, one)
		}
	}
}

// TestTheAnswerHoldsToItsSchema, which is all that a program that reads it can know of it.
func TestTheAnswerHoldsToItsSchema(t *testing.T) {
	text, err := os.ReadFile("../../docs/reference/status-v3.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	published, err := jsonschema.UnmarshalJSON(bytes.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	closes(t, published)
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("status.json", published); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile("status.json")
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]Known{"never started": {Config: refused}, "stopped": bare(), "busy": busy(t)}
	long := busy(t)
	long.History = slices.Repeat(long.History, LastJobs)
	all["it has worked for long"] = long
	for _, is := range words[state.AdmissionState](t, "host_admission_state") {
		k := busy(t)
		k.Seen.Host.Admission.State, all["its admission is "+string(is)] = is, k
	}
	for _, is := range words[state.Purpose](t, "runners_purpose") {
		k := busy(t)
		k.Seen.Runners[0].Purpose, all["its runner is for a "+string(is)] = is, k
	}
	for name, k := range all {
		answer, err := jsonschema.UnmarshalJSON(strings.NewReader(written(t, k)))
		if err := errors.Join(err, schema.Validate(answer)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestEachFieldSaysWhatItIsOf, by a machine on which no two things are alike: whoever keeps the documents would
// not see that one has the word of another.
func TestEachFieldSaysWhatItIsOf(t *testing.T) {
	const ofGitHub = "ghcr.io/actions/actions-runner" // as the state has the image of a profile that names none
	k, code := busy(t), 3
	after := func(minutes int) time.Time { return at.Add(time.Duration(minutes) * time.Minute) }
	why := func(code string, minutes int) state.ErrorInfo {
		return state.ErrorInfo{Code: code, Message: "of " + code, Since: after(minutes)}
	}
	k.Floor, k.Supported, k.Attention = "29.10.0", false, k.Attention[1:]
	k.Attention[0].Since = after(1)
	h := &k.Seen.Host
	h.Engine.LiveRestore, h.Engine.Capacity.SwapBytes = true, 4<<30
	h.IsolationCheckedAt, h.IsolationFailures = after(2), []string{"port 22"}
	h.DisksMeasuredAt, h.DisksErrorSince, h.Admission.ChangedAt = after(3), after(4), after(5)
	h.UnservedTargets[0].ErrorInfo = why("runner_group_missing", 6)
	k.Seen.Images = []state.Image{{Reference: ofGitHub, Digest: "sha256:2", State: state.ImageFailed, ErrorInfo: why("image_refused", 7), RunnerVersion: "2.339.1", RunnerEOLAt: after(8), RunnerEOLSource: "runpool"}}
	k.Seen.Sets = []state.ScaleSet{{ID: 1, GitHubID: 8, Name: "linux.x64.b7f3c1d2-1", Target: target, RunnerGroup: state.RunnerGroup{Name: "Default"}, Profile: "linux", State: state.ScaleSetFailed,
		Labels: []state.Label{{Name: "linux", LastRequestedAt: after(9)}}, ErrorInfo: why("github_failing", 10), LastContactAt: after(11), AssignedJobs: 2, AssignedJobsCountedAt: at}}
	runs := state.Runner{ID: 3, Name: "linux-3", Purpose: state.ForJob, ScaleSetID: 1, Profile: "linux", Size: size, State: state.RunnerFinished, CreatedAt: after(12), FirstBusyAt: after(13), FinishedAt: after(14),
		ExitCode: &code, StopReason: "job_timeout", Job: state.Job{Repository: "acme/app", Name: "test", RunID: 7, Labels: []string{"linux", "x64"}, Result: "failed"}}
	over := state.Runner{ID: 4, Name: "linux-4", Purpose: state.ForJob, ScaleSetID: 1, Profile: "linux", Size: size, State: state.RunnerRemoved, CreatedAt: after(15), FirstBusyAt: after(16), FinishedAt: after(17)}
	k.Seen.Runners, k.History = []state.Runner{runs, over}, []state.Runner{over}
	k.Volumes[0].LastUsedAt, k.Volumes[0].Retiring = after(18), true
	k.Seen.Loops[0].LastHeartbeatAt, k.Seen.Loops[0].ErrorSince = after(19), after(20)

	const wants = `{"schemaVersion":3,"version":"2.0.0","instance":"b7f3c1d2","takenAt":"2026-12-25T15:00:00Z","controller":"running",
"config":{"path":"/config.yaml","valid":true,"errors":[],"warnings":["/config.yaml: it is old"]},
"attention":[{"code":"session_down","about":"https://github.com/acme","message":"503","since":"2026-12-25T15:01:00Z"}],
"host":{"engine":{"name":"docker","version":"29.10.1","supported":false,"floor":"29.10.0","liveRestore":true},
"isolation":{"mode":"none","checkedAt":"2026-12-25T15:02:00Z","failures":["port 22"],"unheard":["IPv6"]},
"nanoCPUs":{"total":5000000000,"reserved":1000000000,"used":1000000000},"memoryBytes":{"total":17179869184,"reserved":1073741824,"used":2147483648},
"swapBytes":{"total":4294967296,"reserved":0,"used":0},
"disks":{"measuredAt":"2026-12-25T15:03:00Z","error":{"message":"no such disk","since":"2026-12-25T15:04:00Z"},"fileSystems":[{"holds":["state"],"freeBytes":9}]},
"admission":{"state":"closed","code":"disk_low","message":"it is low","changedAt":"2026-12-25T15:05:00Z"}},
"runnerImages":[{"reference":"IMAGE","digest":"sha256:2","profiles":["linux"],"state":"failed",
"error":{"code":"image_refused","message":"of image_refused","since":"2026-12-25T15:07:00Z"},"runnerVersion":"2.339.1","runnerEOLAt":"2026-12-25T15:08:00Z","runnerEOLSource":"runpool"}],
"scaleSets":[{"id":1,"githubID":8,"name":"linux.x64.b7f3c1d2-1","url":"https://github.com/acme","runnerGroup":"Default","profile":"linux",
"labels":[{"name":"linux","lastRequestedAt":"2026-12-25T15:09:00Z"}],"state":"failed","error":{"code":"github_failing","message":"of github_failing","since":"2026-12-25T15:10:00Z"},
"lastContactAt":"2026-12-25T15:11:00Z","assignedJobs":2,"runners":1,"fitsNow":3}],
"unservedTargets":[{"url":"https://github.com/acme","runnerGroup":"builders","error":{"code":"runner_group_missing","message":"of runner_group_missing","since":"2026-12-25T15:06:00Z"}}],
"runners":[{"name":"linux-3","purpose":"job","scaleSetID":1,"url":"https://github.com/acme","profile":"linux","state":"finished",
"job":{"repository":"acme/app","name":"test","runID":7,"labels":["linux","x64"],"result":"failed"},
"createdAt":"2026-12-25T15:12:00Z","firstBusyAt":"2026-12-25T15:13:00Z","finishedAt":"2026-12-25T15:14:00Z","exitCode":3,"stopReason":"job_timeout"},OVER],
"history":{"total":7,"last":[OVER]},
"cacheVolumes":[{"name":"cache-1","url":"https://github.com/acme","runner":"linux-3","lastUsedAt":"2026-12-25T15:18:00Z","retiring":true}],
"loops":[{"name":"count","lastHeartbeatAt":"2026-12-25T15:19:00Z","error":{"message":"503","since":"2026-12-25T15:20:00Z"}}]}`
	var want bytes.Buffer
	if err := json.Indent(&want, []byte(strings.NewReplacer("\n", "", "IMAGE", ofGitHub, "OVER", `{"name":"linux-4","purpose":"job","scaleSetID":1,"url":"https://github.com/acme","profile":"linux","state":"removed","job":null,`+
		`"createdAt":"2026-12-25T15:15:00Z","firstBusyAt":"2026-12-25T15:16:00Z","finishedAt":"2026-12-25T15:17:00Z","exitCode":null,"stopReason":null}`).Replace(wants)), "", "  "); err != nil {
		t.Fatal(err)
	}
	has, lines := strings.Split(written(t, k), "\n"), strings.Split(want.String(), "\n")
	for i := range min(len(has), len(lines)) {
		if has[i] != lines[i] {
			t.Fatalf("line %d says %q; want %q", i+1, has[i], lines[i])
		}
	}
	if len(has) != len(lines)+1 { // The document ends its last line.
		t.Errorf("it has %d lines; want %d", len(has), len(lines))
	}
	if c := Of(Known{Config: refused}, at).Config; c.Valid || len(c.Errors) != 3 || !strings.HasPrefix(c.Errors[0], "a store of 1.x") ||
		!slices.Equal(c.Errors[1:], []string{"/config.yaml: isolation: it is wrong", "/config.yaml: and so is this"}) {
		t.Errorf("of a configuration that is refused it gives %+v", c)
	}
}

// TestWhatIsNotKnownIsNotZero: a number that nobody counted reads as an empty machine, and an error that is
// not there as one with no words.
func TestWhatIsNotKnownIsNotZero(t *testing.T) {
	var d struct {
		Host struct {
			Engine, Isolation *any
			NanoCPUs          map[string]*int64
			Disks, Admission  map[string]any
		}
		RunnerImages, ScaleSets, UnservedTargets, Runners, CacheVolumes, Loops []map[string]any
	}
	if err := json.Unmarshal([]byte(written(t, bare())), &d); err != nil {
		t.Fatal(err)
	}
	if h := d.Host; h.Engine != nil || h.Isolation != nil || h.NanoCPUs["total"] != nil || h.NanoCPUs["reserved"] != nil || h.NanoCPUs["used"] == nil {
		t.Errorf("of a machine that nobody has seen it gives %+v", h)
	}
	for _, c := range []struct {
		of    map[string]any
		names string
	}{
		{d.Host.Disks, "measuredAt error"}, {d.Host.Admission, "code message changedAt"},
		{d.RunnerImages[0], "error runnerVersion runnerEOLAt runnerEOLSource"},
		{d.ScaleSets[0], "githubID runnerGroup error lastContactAt assignedJobs fitsNow"},
		{d.UnservedTargets[0], "runnerGroup"}, {d.CacheVolumes[0], "runner"}, {d.Loops[0], "lastHeartbeatAt error"},
		{d.Runners[0], "scaleSetID url job firstBusyAt finishedAt exitCode stopReason"},
	} {
		for name := range strings.FieldsSeq(c.names) {
			if c.of[name] != nil {
				t.Errorf("%s is %v, and nobody knows it", name, c.of[name])
			}
		}
	}
}

// TestTheNumbersOfAMachine: what is free of it, for whom, and what went before.
func TestTheNumbersOfAMachine(t *testing.T) {
	k := busy(t)
	d := Of(k, at)
	if h := d.Host; *h.NanoCPUs.Total != 5e9 || *h.NanoCPUs.Reserved != 1e9 || h.NanoCPUs.Used != 4e9 || h.MemoryBytes.Used != 8<<30 {
		t.Errorf("four runners of one processor and 2 GiB have %+v and %+v", h.NanoCPUs, h.MemoryBytes)
	}
	if len(d.ScaleSets) != len(k.Seen.Sets)-1 || *d.ScaleSets[0].FitsNow != 0 || slices.ContainsFunc(d.ScaleSets, func(s ScaleSet) bool { return s.State == state.ScaleSetRetired || s.Runners != 0 }) {
		t.Errorf("of the scale sets, one of them retired, which has all the runners, it gives %+v", d.ScaleSets)
	}
	if last := d.History.Last; d.History.Total != 7 || len(last) != 1 || last[0].URL == nil || *last[0].URL != target.URL {
		t.Errorf("of the history, which is of a retired scale set, it gives %+v", d.History)
	}
	if c := d.CacheVolumes[0]; *c.Runner != "linux-1" {
		t.Errorf("the cache volume is of %q", *c.Runner)
	}
	if of := d.RunnerImages[0].Profiles; !slices.Equal(of, []string{"java"}) {
		t.Errorf("the image is of the profiles %q; want java", of)
	}
	k.Seen.Runners[2].ScaleSetID, k.Seen.Runners = 1, k.Seen.Runners[2:]
	if s := Of(k, at).ScaleSets[0]; s.Runners != 1 || *s.FitsNow != 2 {
		t.Errorf("with 2 runners, one of them its own, a scale set has %d and room for %d; want 1 and 2", s.Runners, *s.FitsNow)
	}
	lacks := file
	lacks.Reserve.Swap, k.Config.File, k.Seen.Host.Engine.SwapError = 1, &lacks, "no such file"
	if d := Of(k, at); d.Host.SwapBytes.Total != nil || *d.ScaleSets[0].FitsNow != 0 {
		t.Errorf("nobody could read the swap, of which the reserve asks for some, and it gives %+v and room for %d", d.Host.SwapBytes, *d.ScaleSets[0].FitsNow)
	}
}

// TestATerminalObeysNoJob: whoever writes a workflow names its jobs, and a person may print the document.
func TestATerminalObeysNoJob(t *testing.T) {
	k, name := busy(t), "a\x1b[2J \x7f \u009b2J \u202e \U000e0001 ñ <b>"
	k.History[0].Job.Name = name
	text := written(t, k)
	if strings.ContainsAny(text, "\x1b\x7f\u009b\u202e\U000e0001") || !strings.Contains(text, "ñ <b>") {
		t.Errorf("a terminal would obey what it gives, or a person cannot read it")
	}
	var back Document
	if err := json.Unmarshal([]byte(text), &back); err != nil || back.History.Last[0].Job.Name != name {
		t.Errorf("a program reads the name %q in it, with the error %v; want %q", back.History.Last[0].Job.Name, err, name)
	}
}
