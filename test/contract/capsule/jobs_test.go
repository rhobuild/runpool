// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package capsule_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	maker "github.com/rhobuild/runpool/v2/internal/capsule"
	"github.com/rhobuild/runpool/v2/internal/engine"
	"github.com/rhobuild/runpool/v2/internal/helper"
	"github.com/rhobuild/runpool/v2/internal/helper/protocol"
	"github.com/rhobuild/runpool/v2/internal/secret"
	"github.com/rhobuild/runpool/v2/test/contract/capsule/prober/wire"
)

// runSh stands where GitHub's image has the program that starts its listener. What it is
// given as its credential is a mark, and all that the job writes has it.
const runSh = `#!/bin/bash
cp /bin/bash /tmp/` + protocol.ListenerName + ` && cp /bin/bash /tmp/` + helper.WorkerName + ` || exit 1
export MARK="${` + helper.CredentialName + `:?}"
exec /tmp/` + protocol.ListenerName + ` -c '/tmp/` + helper.WorkerName + ` /steps; exit $?'
`

// steps are what a workflow asks of its runner. The first that does not hold ends the job
// with its line in the log. A job that did them all ends with how many jobs its cache knows.
const steps = `set -eEuo pipefail
trap 'echo "line $LINENO does not hold" >&2; exit 1' ERR
again() { for _ in {1..100}; do "$@" 2>/dev/null && return; sleep 0.1; done; "$@"; }
mkdir /tmp/work && cd /tmp/work

# The helper looks for a job each second. So this one does no work before the test has heard
# of it, or a fast machine would be done before anybody looked.
until [ -e /tmp/heard ]; do sleep 0.1; done

# What its profile gives is there: each variable over the one of the image, each file of
# whom it is for, and the settings of its Docker.
[ "$ImageOS" = "$MARK" ]
[ "$(stat --format '%U %a' /opt/given /opt/given/tell.sh /home/runner/.given /home/runner/.given/file | tr '\n' ' ')" = 'root 755 root 755 runner 755 runner 600 ' ]
[ "$(/opt/given/tell.sh)" = "$MARK" ]
[ "$(cat /home/runner/.given/file)" = given ]
[ "$(docker info --format '{{.Labels}}')" = '[given=yes]' ]

# What a job prints is its own, also in the words of the helper.
echo '{"word":"failed","why":"'"$MARK"'"}'
echo "$MARK" >&2

# A download arrives whole.
sum=$(cat /sum)
[ "$(/prober fetch ` + open + `:443 give 8388608)" = "$sum" ]

# A service is reached by its name from a container of the job, and by its port from a step.
docker import /idle.tar idle:1
docker network create job
mkdir www && echo "$MARK" >www/text
docker run --detach --name service --network job --publish 8080:80 --volume "$PWD/www:/www:ro" idle:1 /bin/busybox httpd -f -p 80 -h /www
[ "$(again docker run --rm --network job idle:1 /bin/busybox wget -qO - http://service/text)" = "$MARK" ]
[ "$(again busybox wget -qO - http://127.0.0.1:8080/text)" = "$MARK" ]

# An image is built, and a step of its build reaches the internet.
cp /prober . && cat >Dockerfile <<'END'
FROM idle:1
COPY prober /prober
RUN ["/prober", "fetch", "` + open + `:443", "give", "8388608"]
COPY www /www
END
docker build --tag built:1 .
[ "$(docker run --rm built:1 /bin/busybox cat /www/text)" = "$MARK" ]

# An image for the other architecture is built, and starts: both by an emulator that the
# job brings. It stays in the kernel of the machine, so a job after the first shows nothing.
if [ ! -s /cache/jobs ]; then
	case $(uname -m) in x86_64) other=arm64 named=aarch64 ;; *) other=amd64 named=x86_64 ;; esac
	docker import /emulators.tar emulators:1
	# The variable is one of the image that an import leaves out: this emulator looks for a
	# name that the kernel gives it only so. The program ends well also when it installs
	# nothing, and the build tells.
	docker run --rm --privileged --env QEMU_PRESERVE_ARGV0=1 emulators:1 /usr/bin/binfmt --install "$other"
	docker import --platform "linux/$other" "/$other.tar" other:1
	printf 'FROM other:1\nRUN uname -m >/machine\n' | docker build --platform "linux/$other" --tag built:2 -
	[ "$(docker run --rm --platform "linux/$other" built:2 sh -c 'cat /machine; uname -m' | tr '\n' ' ')" = "$named $named " ]
fi

# What a job leaves in its cache is there for the next one.
echo "$MARK" >>/cache/jobs
exit $((40 + $(wc -l </cache/jobs)))
`

// worker makes an image for a job with files of its own, and gives it as the engine tells it.
func (g *ground) worker(t *testing.T, files map[string]string) engine.Image {
	t.Helper()
	folder, named := t.TempDir(), strings.ToLower(name(t, "image"))
	given := filepath.Join(folder, "given")
	program, err := os.ReadFile(g.prober)
	if err != nil {
		t.Fatal(err)
	}
	files["prober"] = string(program)
	// A copy of the whole folder would give to root the folders that the image has already,
	// and then its user could write in none of them.
	recipe := "FROM " + jobName + "\n"
	for path, text := range files {
		recipe += "COPY given/" + path + " /" + path + "\n"
		path = filepath.Join(given, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ask(t, recipe, "build", "--quiet", "--tag", named, "--file", "-", folder)
	t.Cleanup(func() { tidy(t, "image", "rm", named) })
	made, err := g.engine.Image(t.Context(), named)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// maker is that of a controller whose image is the one of Runpool.
func (g *ground) maker(t *testing.T) maker.Maker {
	t.Helper()
	root := t.TempDir()
	id := ask(t, "", "create", g.image, "nothing")
	defer ask(t, "", "rm", "--volumes", id)
	for _, each := range []string{"runpool-helper", "runpool-tools"} {
		ask(t, "", "cp", id+":/"+each, filepath.Join(root, each))
	}
	return maker.Maker{Engine: detour{g.engine, g}, Image: g.image, Files: os.DirFS(root), Architecture: runtime.GOARCH}
}

// detour is the engine of a ground, on which each gateway goes out by the internet of the test.
type detour struct {
	engine.Engine
	ground *ground
}

func (d detour) OpenJobNetwork(ctx context.Context, uplink engine.Network, c engine.Container) (engine.JobNetwork, error) {
	network, err := d.Engine.OpenJobNetwork(ctx, uplink, c)
	if err != nil {
		return network, err
	}
	return network, d.ground.goOut(network.Gateway)
}

// told is what a controller hears of a job beside its end.
type told struct {
	sync.Mutex
	busy    int
	trouble []error
}

func (h *told) tell(busy func()) maker.Tell {
	return maker.Tell{
		Busy: func() {
			h.Lock()
			defer h.Unlock()
			if h.busy++; h.busy == 1 {
				busy()
			}
		},
		Trouble: func(err error) {
			h.Lock()
			defer h.Unlock()
			h.trouble = append(h.trouble, err)
		},
	}
}

// heard gives how often the runner was told to be busy, and what trouble there was.
func (h *told) heard() (int, error) {
	h.Lock()
	defer h.Unlock()
	return h.busy, errors.Join(h.trouble...)
}

// work is a job on a ground. All that is of it leaves with its test, whatever becomes of it.
func (g *ground) work(t *testing.T, m maker.Maker, runner string, image engine.Image) maker.Job {
	t.Helper()
	t.Cleanup(func() {
		if t.Failed() {
			said, err := exec.Command("docker", "logs", "runpool-"+g.instance+"-"+runner+"-"+string(engine.PartCapsule)).CombinedOutput()
			t.Logf("the log of the %s job, %v:\n%s", runner, err, said)
		}
		ctx, done := context.WithTimeout(context.WithoutCancel(t.Context()), time.Minute) //nolint:forbidigo // the test has ended, and what it made has to leave
		defer done()
		if err := m.Remove(ctx, g.instance, runner); err != nil {
			t.Error(err)
		}
	})
	return maker.Job{
		Instance: g.instance, Runner: runner, Image: image, Wall: engine.WallNone, Uplink: g.uplink, Reach: g.reach(t),
		Limits: engine.Limits{Processors: 2e9, Memory: 3 << 30, Processes: 2048, Log: 8 << 20, Stop: 20 * time.Second},
	}
}

// left names what a runner has on the engine.
func (g *ground) left(t *testing.T, runner string) []string {
	t.Helper()
	all, err := g.engine.Owned(t.Context(), engine.Owner{Instance: g.instance, Runner: runner})
	if err != nil {
		t.Fatal(err)
	}
	var its []string
	for _, one := range all {
		its = append(its, string(one.Owner.Part))
	}
	slices.Sort(its)
	return its
}

// A job does here what a workflow asks of its runner, one after another in one lane of the
// cache. The controller leaves the second one at its work, and another takes it up. Once both
// are gone, the network of the machine is what it was: a rule or a setting that stays would
// hold for whatever else is on it. So nothing is beside this test.
func TestJobsRunFromTheirStartToTheirEnd(t *testing.T) {
	g := newGround(t)
	// For the first closed network Docker loads modules of the kernel, and it keeps them.
	g.gateway(t, "before", g.reach(t))
	before := rested(t)
	sum := sha256.New()
	if _, err := io.Copy(sum, wire.Bytes(8<<20)); err != nil {
		t.Fatal(err)
	}
	image := g.worker(t, map[string]string{"home/runner/run.sh": runSh, "steps": steps, "sum": hex.EncodeToString(sum.Sum(nil))})
	m := g.maker(t)
	lane := name(t, "cache")
	if err := g.engine.MakeVolume(t.Context(), lane, engine.Owner{Instance: g.instance, Part: engine.PartCache}); err != nil {
		t.Fatal(err)
	}
	// What is said here first is done last, so no job has it any more.
	t.Cleanup(func() { tidy(t, "volume", "rm", lane) })

	for i, runner := range []string{"first", "second"} {
		job, mark, left := g.work(t, m, runner, image), "mark-of-the-"+runner, runner == "second"
		job.Cache = lane
		job.Variables = []secret.Text{secret.Hide("ImageOS=" + mark)}
		job.Files = []maker.File{
			{Path: "/etc/docker/daemon.json", Content: secret.Hide(`{"labels": ["given=yes"]}`)},
			{Path: "/home/runner/.given/file", Content: secret.Hide("given")},
			{Path: "/opt/given/tell.sh", Content: secret.Hide("#!/bin/sh\necho \"$ImageOS\"\n"), Execute: true},
		}
		var hears told
		asked := 0
		ask := func(_ context.Context, version string) (secret.Text, error) {
			if asked++; version == "" {
				t.Error("the credential is asked for with no version of the runner")
			}
			return secret.Hide(mark), nil
		}
		life, end := context.WithTimeout(t.Context(), soon)
		defer end()
		ctx, leave := context.WithCancel(life)
		defer leave()
		// Whoever tells that a job began may not wait for what is done about it.
		var going sync.WaitGroup
		defer going.Wait()
		goesOn := func() {
			going.Go(func() {
				if _, err := docker("", "exec", "runpool-"+g.instance+"-"+runner+"-"+string(engine.PartCapsule), "touch", "/tmp/heard"); err != nil {
					t.Error(err)
				}
			})
		}
		begun := goesOn
		if left {
			begun = leave
		}
		state, err := m.Run(ctx, job, ask, hears.tell(begun))
		if left {
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("the controller left the job, and was told %+v, %v", state, err)
			}
			// The job goes on once the other one has heard of it, so it is taken up at its work.
			var later told
			state, err = m.Stay(life, g.instance, runner, later.tell(goesOn))
			_, trouble := later.heard()
			err = errors.Join(err, trouble)
		}
		if err != nil || state.Code != 41+i {
			t.Fatalf("the %s job ended with %+v, %v; want the code %d", runner, state, err, 41+i)
		}
		busy, trouble := hears.heard()
		if busy == 0 || trouble != nil || asked != 1 {
			t.Fatalf("the %s job was told busy %d times, its credential was asked for %d times, and the trouble was: %v", runner, busy, asked, trouble)
		}
		if err := m.Remove(t.Context(), g.instance, runner); err != nil {
			t.Error(err)
		}
		if its := g.left(t, runner); len(its) != 0 {
			t.Errorf("the %s job left %q", runner, its)
		}
	}
	comesBack(t, before)
}

// A job whose own Docker cannot start, or one of whose files has no place in its image, is
// told with the reason before a credential is asked for, and nothing of it stays.
func TestAJobThatCannotStartLeavesNothing(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	const setting = "no-such-setting"
	image := g.worker(t, map[string]string{"etc/docker/daemon.json": `{"` + setting + `": true}`})
	m := g.maker(t)
	for runner, test := range map[string]struct {
		files []maker.File
		why   string
	}{
		"none":   {nil, setting},
		"linked": {[]maker.File{{Path: "/bin/given", Content: secret.Hide("given")}}, "the file /bin/given: /bin is a link to "},
	} {
		job, hears := g.work(t, m, runner, image), told{}
		job.Files = test.files
		state, err := m.Run(t.Context(), job, func(context.Context, string) (secret.Text, error) {
			t.Error("the credential is asked for")
			return secret.Hide("none"), nil
		}, hears.tell(func() {}))
		if err == nil || !strings.Contains(err.Error(), test.why) {
			t.Fatalf("the job %s is told %+v, %v, and not %q", runner, state, err, test.why)
		}
		if its := g.left(t, runner); !slices.Contains(its, string(engine.PartCapsule)) || !slices.Contains(its, string(engine.PartGateway)) {
			t.Errorf("before it is removed it has %q, with no capsule or no gateway", its)
		}
		if err := m.Remove(t.Context(), g.instance, runner); err != nil {
			t.Error(err)
		}
		if its := g.left(t, runner); len(its) != 0 {
			t.Errorf("it left %q", its)
		}
	}
}

// The inside of a job is tried before its capsule is ready, with nothing of the internet: no image is
// pulled for it. What the profile spoils is told as the step that a job cannot do.
func TestTheInsideOfAJobIsTried(t *testing.T) {
	t.Parallel()
	g := newGround(t)
	image := g.worker(t, map[string]string{})
	m := g.maker(t)
	ready := errors.New("it is ready")
	for runner, test := range map[string]struct {
		variables []secret.Text
		settings  string
		why       string // or it is ready
	}{
		"plain": {},
		// Its containers see all the groups of their Docker, and not their own alone. Its variables name what
		// a job has and a try has not: a builder that a step makes, and a folder in the cache.
		"given": {
			variables: []secret.Text{secret.Hide("BUILDX_BUILDER=made-by-a-job"), secret.Hide("BUILDX_CONFIG=" + maker.CacheFolder + "/buildx")},
			settings:  `{"default-cgroupns-mode": "host"}`,
		},
		"spoilt": {variables: []secret.Text{secret.Hide("DOCKER_API_VERSION=1.0")}, why: "a job cannot make an image: docker import: "},
	} {
		job, hears := g.work(t, m, runner, image), told{}
		job.Try, job.Variables = true, test.variables
		job.Reach.Denied = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/1"), netip.MustParsePrefix("128.0.0.0/1")}
		if test.settings != "" {
			job.Files = []maker.File{{Path: "/etc/docker/daemon.json", Content: secret.Hide(test.settings)}}
		}
		life, end := context.WithTimeout(t.Context(), soon) // A try may take longer, and the suite could not clean after it.
		defer end()
		state, err := m.Run(life, job, func(context.Context, string) (secret.Text, error) {
			return secret.Text{}, ready
		}, hears.tell(func() {}))
		if errors.Is(err, ready) != (test.why == "") || err == nil || !strings.Contains(err.Error(), test.why) {
			t.Fatalf("the job %s is told %+v, %v; want %q", runner, state, err, test.why)
		}
		if err := m.Remove(t.Context(), g.instance, runner); err != nil {
			t.Error(err)
		}
	}
}
