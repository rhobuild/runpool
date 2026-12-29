// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"go.yaml.in/yaml/v4"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/doctor"
	"github.com/rhobuild/runpool/v2/internal/state"
)

// token is where the delivered configuration has its secret.
const token = "/run/secrets/runpool/token"

// delivered reads what a file that an operator copies says of these fields.
func delivered(t *testing.T, name string, fields any) {
	t.Helper()
	text, err := os.ReadFile("../../deploy/" + name)
	if err == nil {
		err = yaml.Unmarshal(text, fields)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// service is what the Compose file says of the controller, as far as the program has a part in it.
type service struct {
	Labels  map[string]string
	Network string `yaml:"network_mode"`
	Restart string
	Stop    time.Duration `yaml:"stop_grace_period"`
	Volumes []struct{ Target string }
	Health  struct {
		Test    []string
		Timeout time.Duration
		Start   time.Duration `yaml:"start_period"`
	} `yaml:"healthcheck"`
}

// TestTheComposeFileFitsTheProgram: Docker kills no controller that still leaves in order, nor a health
// check that has yet to say why it fails. A controller that starts well is never unhealthy, and what the
// program opens is where the file puts it.
func TestTheComposeFileFitsTheProgram(t *testing.T) {
	var file struct{ Services map[string]service }
	delivered(t, "compose/compose.yaml", &file)
	it, there := file.Services["runpool"]
	if !there {
		t.Fatal("it has no service runpool, by which every page calls it")
	}
	if it.Labels["io.runpool.controller"] != "true" || it.Network != "host" {
		t.Errorf("no controller starts with the labels %v on the network %q", it.Labels, it.Network)
	}
	if it.Restart != "always" {
		t.Errorf("with %q Docker may leave the controller stopped, and no job begins", it.Restart)
	}
	if it.Stop <= leaves+tells {
		t.Errorf("Docker kills the controller after %s, which may need %s to leave", it.Stop, leaves+tells)
	}
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		_, err := inTime(t.Context(), alives, "a disk that hangs", func(context.Context) (none struct{}, err error) {
			<-t.Context().Done()
			return none, nil
		})
		if needs := time.Since(began) + tells; err == nil || it.Health.Timeout <= needs {
			t.Errorf("Docker ends the health check after %s, which may need %s to say %v", it.Health.Timeout, needs, err)
		}
	})
	if it.Health.Start < state.Silence {
		t.Errorf("a start has %s to give signs of life, and they may take %s", it.Health.Start, state.Silence)
	}
	if test := it.Health.Test; len(test) < 3 || test[0] != "CMD" || test[1] != "/runpool" {
		t.Errorf("the health check is %q, and the image has the program at /runpool", test)
	} else if code := (Command{Out: t.Output(), Err: t.Output()}).Run(t.Context(), test[2:]); code == mistyped {
		t.Errorf("the program does not know its health check, %q", test)
	}
	for _, opened := range []string{config.Path, filepath.Join(filepath.Dir(config.Path), "files"), filepath.Dir(token), folder, "/var/run/docker.sock"} {
		if !slices.ContainsFunc(it.Volumes, func(v struct{ Target string }) bool { return v.Target == opened }) {
			t.Errorf("it gives the container no %s", opened)
		}
	}
}

// TestTheExamplesServeEachOther: the doctor has nothing against the configuration with a token in its place,
// and the job of the workflow gets a profile of it.
func TestTheExamplesServeEachOther(t *testing.T) {
	var asks struct {
		Jobs map[string]struct {
			RunsOn string `yaml:"runs-on"`
		}
	}
	delivered(t, "workflows/example.yml", &asks)
	example, err := os.ReadFile("../../deploy/compose/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text, _ := withToken(t, strings.Replace(string(example), token, "/run/token", 1), 0o600)

	var says bytes.Buffer
	c := Command{Out: &says}
	if code := c.run(t.Context(), []string{"doctor", "--config-only", "--config", written(t, text)}, c.doctor(doctor.Machine{Folder: t.TempDir()})); code != done {
		t.Errorf("the doctor ends with %d, and says\n%s", code, &says)
	}
	f, err := config.Parse("config.yaml", []byte(text), "amd64")
	if err != nil {
		t.Fatal(err)
	}
	for name, job := range asks.Jobs {
		if !slices.ContainsFunc(f.Profiles, func(p config.Profile) bool { return p.Name == job.RunsOn }) {
			t.Errorf("the job %s asks for %q, which is no profile of the configuration", name, job.RunsOn)
		}
	}
	if len(asks.Jobs) == 0 {
		t.Error("the workflow has no job")
	}
}
