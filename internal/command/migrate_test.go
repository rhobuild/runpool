// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package command

import (
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/rhobuild/runpool/v2/internal/config"
)

// full is a disk that has room for some bytes.
type full struct{ left int }

func (f *full) Write(text []byte) (int, error) {
	if len(text) > f.left {
		return f.left, errors.New("no space left")
	}
	f.left -= len(text)
	return len(text), nil
}

// TestMigrateEndsWellOnlyWithAWholeFile, which has nothing beside the configuration: whoever types the
// command sends it to a file. What a person has to know is told apart.
func TestMigrateEndsWellOnlyWithAWholeFile(t *testing.T) {
	data, err := os.ReadFile("../migration/translate/v1/testdata/v1.3.0/config.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	example := string(data)
	// An App has an installation for each account, so version 2 does not take one for two.
	twice := strings.NewReplacer("type: token\n", "type: github_app\n    clientID: a\n    installationID: 1\n", "tokenFile:", "privateKeyFile:",
		"example-company/app", "example-person/app").Replace(example)
	for name, one := range map[string]struct {
		path         string
		to           io.Writer // or a buffer
		code         int
		file, passes bool // it writes one, and version 2 takes it
		says         []string
	}{
		"the example of 1.3.0":  {written(t, example), nil, done, true, true, []string{"other.yaml:19:16: scheduling.parallelism: ", "\ntiers[].parallelism, line 70: "}},
		"one to correct":        {written(t, twice), nil, failed, true, false, []string{"\nthe new file:"}},
		"one that is not read":  {written(t, example+"tag: !!str a\n"), nil, failed, false, false, []string{"other.yaml:98:6: ?: "}},
		"no file":               {t.TempDir(), nil, failed, false, false, []string{"it is a folder"}},
		"a disk with less room": {written(t, example), &full{100}, failed, false, false, []string{"no space left"}},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errs bytes.Buffer
			to := one.to
			if to == nil {
				to = &out
			}
			c := Command{Out: to, Err: &errs}
			code := c.run(t.Context(), []string{"migrate", "--config", one.path}, c.migrate())
			if code != one.code || slices.ContainsFunc(one.says, func(line string) bool { return !strings.Contains(errs.String(), line) }) {
				t.Errorf("it ends with %d and has to say %q, and says\n%s", code, one.says, &errs)
			}
			if _, err := config.Parse("new", out.Bytes(), "amd64"); (out.Len() > 0) != one.file || (err == nil) != one.passes {
				t.Errorf("version 2 says %v of what it writes:\n%s", err, &out)
			}
		})
	}
}
