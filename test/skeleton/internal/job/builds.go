// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package job

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/rhobuild/runpool/v2/internal/atomicfile"
	"github.com/rhobuild/runpool/v2/test/skeleton/internal/result"
	"github.com/rhobuild/runpool/v2/tools/again"
)

// RunnerVersion is the version of GitHub's runner that the trial runs on: that
// of the image of its jobs, and of the files that the steps download.
const RunnerVersion = "2.339.1"

// file is something public with a known checksum.
type file struct{ address, sum string }

var (
	// large is an archive of a release of GitHub's runner, of some 90 MB. Its
	// address sends to another, as most downloads of a job do.
	large = file{
		"https://github.com/actions/runner/releases/download/v" + RunnerVersion + "/actions-runner-linux-arm64-" + RunnerVersion + ".tar.gz",
		"e281e58381a03c67a5f4387b0323ac57c879e24872a46e14570b1ef0690f49d0",
	}
	// small is what a step of a build brings.
	small = file{
		"https://raw.githubusercontent.com/actions/runner/v" + RunnerVersion + "/LICENSE",
		"621a1e0b6163b9d63fe780b9d6f5a7f775a5781065024a1ebf8010726c44cec1",
	}
)

// errBusy is an answer of a server that says nothing of the way to it.
var errBusy = errors.New("the server answers that it cannot now")

// Fetch downloads a file and compares its checksum. It asks again only a server that
// answered that it cannot now: a way that fails once and not the next time is what this
// trial looks for.
func Fetch(ctx context.Context, client *http.Client, log io.Writer, address, sum string) (size int64, err error) {
	tell := func(why string) { fmt.Fprintln(log, why) }
	busy := again.Do(ctx, tell, func(ctx context.Context) error {
		if size, err = fetch(ctx, client, address, sum); errors.Is(err, errBusy) {
			return err
		}
		return nil
	})
	return size, cmp.Or(busy, err)
}

func fetch(ctx context.Context, client *http.Client, address, sum string) (int64, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	answer, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	defer func() { _ = answer.Body.Close() }() // The checksum judges what was read.
	if answer.StatusCode >= http.StatusInternalServerError || answer.StatusCode == http.StatusTooManyRequests {
		return 0, fmt.Errorf("%s: %s: %w", address, answer.Status, errBusy)
	}
	if answer.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s: %s", address, answer.Status)
	}
	hash := sha256.New()
	size, err := io.Copy(hash, answer.Body)
	if err != nil {
		return size, fmt.Errorf("%s: after %d bytes: %w", address, size, err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != sum {
		return size, fmt.Errorf("%s: its checksum is %s and not %s", address, got, sum)
	}
	return size, nil
}

func (b *bench) download(ctx context.Context) (string, error) {
	began := time.Now()
	size, err := Fetch(ctx, http.DefaultClient, b.log, large.address, large.sum)
	return fmt.Sprintf("%d bytes in %s, with the right checksum", size, time.Since(began).Round(time.Millisecond)), err
}

// build makes an image with a file of the job and a step that downloads, and
// reads the file back from a container of it.
func (b *bench) build(ctx context.Context) (string, error) {
	program, err := os.Executable()
	if err != nil {
		return "", err
	}
	for from, to := range map[string]string{program: "stand-in", "/etc/ssl/certs/ca-certificates.crt": "certificates"} {
		text, err := os.ReadFile(from)
		if err != nil {
			return "", err
		}
		path := filepath.Join(b.folder, "build", to)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := atomicfile.Replace(path, text, 0o755, -1, -1); err != nil {
			return "", err
		}
	}
	if err := b.write("build/text", b.text); err != nil {
		return "", err
	}
	if err := b.write("build/Dockerfile", "FROM "+Busybox+"\n"+
		"COPY stand-in /stand-in\n"+
		"COPY certificates /etc/ssl/certs/ca-certificates.crt\n"+
		"COPY text /text\n"+
		"RUN [\"/stand-in\", \"fetch\", \""+small.address+"\", \""+small.sum+"\"]\n"); err != nil {
		return "", err
	}
	if _, err := b.docker(ctx, "build", "--tag", "built", "build"); err != nil {
		return "", err
	}
	got, err := b.docker(ctx, "run", "--rm", "built", "cat", "/text")
	if err != nil {
		return "", err
	}
	if got != b.text {
		return "", fmt.Errorf("the image holds %q", got)
	}
	return "a step downloaded by its checksum, and a container read the file of the job", nil
}

// other builds for the architecture that this machine is not, and starts what
// it built.
func (b *bench) other(ctx context.Context) (string, error) {
	foreign, machine := "arm64", "aarch64"
	if runtime.GOARCH == "arm64" {
		foreign, machine = "amd64", "x86_64"
	}
	if _, err := b.docker(ctx, "run", "--privileged", "--rm", Emulator, "--install", foreign); err != nil {
		return "", fmt.Errorf("the emulator: %w", err)
	}
	if err := b.write("other/Dockerfile", "FROM "+Busybox+"\nRUN uname -m > /machine\n"); err != nil {
		return "", err
	}
	platform := "linux/" + foreign
	if _, err := b.docker(ctx, "buildx", "build", "--platform", platform, "--load", "--tag", "other", "other"); err != nil {
		return "", err
	}
	got, err := b.docker(ctx, "run", "--rm", "--platform", platform, "other", "sh", "-c", "cat /machine; uname -m")
	if err != nil {
		return "", err
	}
	if got != machine+"\n"+machine {
		return "", fmt.Errorf("the build and the container say %q and not %s", got, machine)
	}
	own, err := b.must(ctx, "uname", "-m")
	if err != nil {
		return "", err
	}
	if own == machine {
		return "", fmt.Errorf("this machine is %s itself: %w", own, result.ErrNoControl)
	}
	return "built and started as " + machine + " on " + own, nil
}
