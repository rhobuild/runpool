// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package secret

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// root is the folder of the repository, from the one of this package.
const root = "../.."

// revealed is each place that takes a secret out of the type that hides it, and
// where the text goes from there. A new one has to send it to whoever asks for
// it, and to nothing that is printed or kept.
var revealed = map[string]string{
	"internal/legacy/capsule/capsule.go Launcher.prepare spec.JITConfig":                        "the input of the capsule that runs the job",
	"internal/capsule/capsule.go Maker.give credential":                                         "the input of the capsule that runs the job",
	"internal/capsule/files.go putFiles one.Content":                                            "a file of the capsule that root alone reads, for the job of its profile",
	"internal/helper/protocol/order.go Order.plain one":                                         "the order, which root alone reads in the capsule, and the programs of the job",
	"internal/engine/docker/errors.go mute one":                                                 "nowhere: it is looked for in an error, to hide it there",
	"internal/engine/docker/images.go loginFor login.Password":                                  "Docker, for the registry that it is of",
	"internal/engine/docker/images.go loginFor login.User":                                      "Docker, for the registry that it is of",
	"internal/githubactions/address_test.go TestARunnerIsOfItsSet jit.Encoded":                  "the simulated GitHub, which starts the runner",
	"internal/githubactions/api.go Client.send bearer":                                          "a request to GitHub",
	"internal/githubactions/api.go newInstallation app.PrivateKey":                              "the client of GitHub, which signs with it",
	"internal/githubactions/auth.go sendable token":                                             "nowhere: what no token has is looked for in it",
	"internal/githubactions/client.go NewClient cfg.Credential.Token":                           "the client of GitHub, which sends it",
	"test/contract/githubactions/contract_test.go newClient at.Token":                           "the client of GitHub, which sends it",
	"test/contract/githubactions/evidence/evidence.go Folder.leaks one":                         "nowhere: it is looked for in what is kept",
	"test/contract/githubactions/rest/client.go Client.call token":                              "a request to GitHub",
	"test/contract/githubactions/runner/ended.go runner.shown r.credential":                     "nowhere: it is looked for in what a runner wrote, to hide it there",
	"test/contract/githubactions/runner/runner.go Place.Start credential":                       "the input of the container that runs GitHub's runner",
	"test/contract/githubactions/place/live/app.go signs key":                                   "the signer of the App that queues the jobs",
	"test/e2e/jobs/controller_test.go newController at.app.Key":                                 "the file that the controller of the test reads it from",
	"internal/legacy/test/e2e/controller/docker_test.go dockerHarness.prepare d.settings.token": "the volume that the controller reads it from",
	"internal/legacy/test/e2e/controller/e2e_test.go settings.showsToken s.token":               "a search of the log for it",
	"internal/legacy/test/e2e/controller/github_test.go githubClient.request g.token":           "a request to GitHub",
}

// apart are the folders that the rule leaves out.
var apart = map[string]string{
	"internal/secret/":                  "it is the type itself",
	"internal/githubactions/simulator/": "what the simulated GitHub gives opens nothing",
	"tools/report-run/":                 "a workflow runs it, and it shares nothing with the product",
}

// TestSecretsAreHidden: a secret has the type that hides it from where the
// controller reads it to where it sends it, so no structure that is printed on the
// way shows it.
func TestSecretsAreHidden(t *testing.T) {
	var found []string
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(file) != ".go" {
			return err
		}
		name := strings.TrimPrefix(filepath.ToSlash(file), root+"/")
		for folder := range apart {
			if strings.HasPrefix(name, folder) {
				return nil
			}
		}
		source, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		reveals, plain, err := secretsIn(name, source)
		for _, field := range plain {
			t.Errorf("%s; a secret is a secret.Text wherever it is kept", field)
		}
		found = append(found, reveals...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range found {
		if revealed[one] == "" {
			t.Errorf("%s: it shows a secret, and the list of this test does not say where the text goes", one)
		}
	}
	for one, to := range revealed {
		if count := len(slices.DeleteFunc(slices.Clone(found), func(other string) bool { return other != one })); count != 1 {
			t.Errorf("%s: it is there %d times; want once, for %s", one, count, to)
		}
	}
}

// secretsIn gives each place of a file that names the method Reveal, with the
// function and what it is asked of, and each field that has the name of a secret
// and another type than the one that hides it.
func secretsIn(name string, source []byte) (reveals, plain []string, err error) {
	parsed, err := parser.ParseFile(token.NewFileSet(), name, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, nil, err
	}
	for _, declared := range parsed.Decls {
		in := name
		if function, ok := declared.(*ast.FuncDecl); ok {
			in += " " + called(function)
		}
		ast.Inspect(declared, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.SelectorExpr:
				if node.Sel.Name == "Reveal" {
					reveals = append(reveals, in+" "+types.ExprString(node.X))
				}
			case *ast.StructType:
				for _, field := range node.Fields.List {
					kept := types.ExprString(field.Type)
					for _, of := range field.Names {
						if namesASecret(of.Name) && kept != "secret.Text" {
							plain = append(plain, fmt.Sprintf("%s has the field %s of type %s", in, of.Name, kept))
						}
					}
				}
			}
			return true
		})
	}
	return reveals, plain, nil
}

// called is the name of a function, after the one of its type if it has one.
func called(function *ast.FuncDecl) string {
	if function.Recv == nil {
		return function.Name.Name
	}
	return strings.TrimPrefix(types.ExprString(function.Recv.List[0].Type), "*") + "." + function.Name.Name
}

// namesASecret knows a secret by the end of its field's name. A field of another
// name, a map, a parameter and a local are for whoever reviews the change.
func namesASecret(field string) bool {
	return slices.ContainsFunc([]string{"token", "password", "privatekey", "secret", "jitconfig", "encoded"}, func(end string) bool {
		return strings.HasSuffix(strings.ToLower(field), end)
	})
}

func TestWhatShowsASecret(t *testing.T) {
	for _, test := range []struct {
		name, source   string
		reveals, plain []string
	}{
		{"what sends it", `func send(t secret.Text) { use(t.Reveal()) }`, []string{"a.go send t"}, nil},
		{"a line of the log", `func (c *Client) ask() { slog.Info("it asks", "with", c.token.Reveal()) }`, []string{"a.go Client.ask c.token"}, nil},
		{"the same one twice", `func send(t secret.Text) { use(t.Reveal()); print(t.Reveal()) }`, []string{"a.go send t", "a.go send t"}, nil},
		{"the method with no call", `func send(t secret.Text) { use(t.Reveal) }`, []string{"a.go send t"}, nil},
		{"inside a function of a function", `func send(t secret.Text) { go func() { use(t.Reveal()) }() }`, []string{"a.go send t"}, nil},
		{"outside every function", `var text = given.Reveal()`, []string{"a.go given"}, nil},
		{"a field that is hidden", `type kept struct { Token, password secret.Text }`, nil, nil},
		{"a field of text", `type kept struct { Token string }`, nil, []string{"a.go has the field Token of type string"}},
		{"a field of bytes", `type kept struct { PrivateKey []byte }`, nil, []string{"a.go has the field PrivateKey of type []byte"}},
		{"the address of a text", `type kept struct { registryPassword *string }`, nil, []string{"a.go has the field registryPassword of type *string"}},
		{"two fields of a line", `type kept struct { JITConfig, clientSecret string }`, nil,
			[]string{"a.go has the field JITConfig of type string", "a.go has the field clientSecret of type string"}},
		{"a type inside a function", `func read() { var in struct { Encoded string } }`, nil, []string{"a.go read has the field Encoded of type string"}},
		{"a field that says where one is", `type kept struct { TokenFile, Name string }`, nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			reveals, plain, err := secretsIn("a.go", []byte("package a\n"+test.source))
			if err != nil || !slices.Equal(reveals, test.reveals) || !slices.Equal(plain, test.plain) {
				t.Errorf("it told %q and %q, %v; want %q and %q", reveals, plain, err, test.reveals, test.plain)
			}
		})
	}
	if _, _, err := secretsIn("a.go", []byte("package")); err == nil {
		t.Error("a file that nobody can read passes for one that shows nothing")
	}
}
