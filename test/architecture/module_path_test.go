package architecture

import (
	"path"
	"strings"
	"testing"
)

// TestNothingImportsAnotherMajorVersion: every other rule here knows the
// module by its path, and a package of v1 has a path that none of them
// matches. Go lets this module import even the internal ones, since they
// are open to every path under github.com/rhobuild/runpool, and /v2 is one.
// So an import that lacks /v2 compiles as soon as go.mod requires v1, and
// links the code of an earlier release into the product.
func TestNothingImportsAnotherMajorVersion(t *testing.T) {
	anyVersion := path.Dir(module) + "/"
	for importer, imports := range importGraph(t) {
		for _, imported := range imports {
			if strings.HasPrefix(imported, anyVersion) && !strings.HasPrefix(imported, module+"/") {
				t.Errorf("%s imports %s, which is not in this module; import it under %s",
					importer, imported, module)
			}
		}
	}
}
