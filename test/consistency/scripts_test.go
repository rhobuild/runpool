package consistency

import (
	"os"
	"strings"
	"testing"
)

func TestEveryShellScriptDeclaresItsExecutionContract(t *testing.T) {
	for _, file := range tracked(t, "*.sh") {
		path := repoPath(file)
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if !strings.HasPrefix(text, "#!/usr/bin/env bash\nset -euo pipefail\n") {
			t.Errorf("%s must start with the repository Bash shebang and strict mode", file)
		}
		if !strings.Contains(text, "# Usage:") {
			t.Errorf("%s states no usage contract", file)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("%s is not executable (mode %v)", file, info.Mode().Perm())
		}
	}
}
