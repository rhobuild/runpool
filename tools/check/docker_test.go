// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package main

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The stand-in of Docker keeps in this folder of the planted tree what an engine
// has: a file for each container, for each image that was loaded and for each base
// that was brought, and what each image holds, below its name.
const host = "engine/"

// ofTheBuild is what a file of an image says to be the program that was compiled.
const ofTheBuild = "the compiled one"

// here reads a file that a test may have planted.
func here(name string) (string, bool) {
	text, err := os.ReadFile(filepath.FromSlash(name))
	return string(text), err == nil
}

func keep(name, text string) {
	if err := (&tree{root: "."}).write(name, text); err != nil {
		panic(err)
	}
}

// refuse says why, as each program does in its error, and gives a code.
func refuse(code int, why ...any) int {
	fmt.Fprintln(os.Stderr, why...)
	return code
}

// ends gives the code of a program that did its work, or did not.
func ends(err error) int {
	if err != nil {
		return refuse(1, err)
	}
	return 0
}

// realGo is the variable that has the path of the true command, for the suites that a
// check runs.
const realGo = "STANDS_FOR_GO"

// standForGo compiles the two programs, as `go run ./tools/build` does, and gives all else
// to the true command. A clone has the image of its tree, unless another one is planted.
func standForGo(args []string) int {
	if args[0] != "run" {
		c := exec.Command(os.Getenv(realGo), args...)
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		var ended *exec.ExitError
		if err := c.Run(); err != nil && !errors.As(err, &ended) {
			return refuse(2, err)
		}
		return c.ProcessState.ExitCode()
	}
	if why, fails := here(host + "go.fails"); fails {
		return refuse(1, why)
	}
	if strings.Join(args, " ") == "run ./tools/build image" {
		cache := os.Getenv("GOCACHE")
		if _, err := os.Stat(cache); cache == "" || !errors.Is(err, fs.ErrNotExist) {
			return refuse(2, "the build cache is not a new one:", cache)
		}
		if _, err := os.Stat("dist/other"); err == nil {
			return ends(errors.Join(os.RemoveAll(built), os.Rename("dist/other", built)))
		}
		return 0
	}
	platform, ok := strings.CutPrefix(strings.Join(args, " "), "run ./tools/build -platform ")
	if !ok {
		return refuse(2, "other orders:", args)
	}
	for _, name := range []string{"runpool", "capsule-supervisor"} {
		keep("dist/"+platform+"/"+name, "\x7fELF "+name+" of "+platform)
	}
	fmt.Println("dist/" + platform)
	return 0
}

// standForGit knows the commit of the planted tree. What it clones has what git ignores
// too, but for what the check brings itself.
func standForGit(args []string) int {
	if len(args) == 5 && slices.Equal(args[:3], []string{"clone", "--quiet", "--no-local"}) {
		return ends(errors.Join(os.CopyFS(args[4], os.DirFS(args[3])), os.RemoveAll(filepath.Join(args[4], "dist", "linux"))))
	}
	if strings.Join(args, " ") != "rev-parse HEAD" {
		return refuse(128, args)
	}
	fmt.Println(thisCommit)
	return 0
}

// brought gives the name below which the stand-in has what a published image holds,
// and whether a call pulled it.
func brought(image string) (name string, there bool) {
	name, _, _ = strings.Cut(path.Base(image), "@")
	_, there = here(host + "bases/" + image)
	return name, there
}

func standForDocker(args []string) int {
	if os.Getenv("DOCKER_DEFAULT_PLATFORM") != "" {
		return refuse(1, "it was asked for the platform of a person")
	}
	if context, ok := here(host + "context"); ok && os.Getenv("DOCKER_CONTEXT") != context {
		return refuse(1, "it was asked of another engine")
	}
	switch args[0] {
	case "version", "info":
		return standForFacts(args)
	case "ps", "network", "volume":
		if args[0] == "ps" && !slices.Contains(args, "--all") {
			return 0 // none of a test is still running
		}
		entries, err := os.ReadDir(host + map[string]string{"ps": "containers", "network": "networks", "volume": "volumes"}[args[0]])
		for _, entry := range entries {
			fmt.Println(entry.Name())
		}
		return map[bool]int{true: 0, false: 1}[err == nil || errors.Is(err, fs.ErrNotExist)]
	case "tag":
		_, loaded := here(host + "loaded/" + strings.TrimPrefix(args[1], tagOf("")))
		if _, pulled := brought(args[1]); !loaded && !pulled {
			return refuse(1, "no such image:", args[1])
		}
		keep(host+"tags/"+args[2], args[1])
		return 0
	case "pull":
		image, platform := args[len(args)-1], strings.Join(args[2:len(args)-1], " ")
		if has, brought := here(host + "bases/" + image); brought && has != platform {
			return refuse(1, "cannot overwrite digest", image)
		}
		keep(host+"bases/"+image, platform)
		return 0
	case "load":
		return standForLoad(args[1:])
	case "build":
		return standForBuild(args[1:])
	case "run":
		return standForRun(args[1:])
	case "rm":
		if len(args) != 4 || !slices.Equal(args[1:3], []string{"--force", "--volumes"}) {
			return refuse(125, "other orders:", args)
		}
		return ends(os.Remove(host + "containers/" + args[3]))
	}
	return refuse(125, "unknown order", args)
}

// standForFacts says what the engine and its machine are.
func standForFacts(args []string) int {
	platform, answers := here(host + "platform")
	if !answers {
		return refuse(1, "no daemon")
	}
	_, architecture, _ := strings.Cut(platform, "/")
	said, known := map[string]string{
		"version --format {{.Server.Os}}/{{.Server.Arch}}": platform,
		"version --format {{json .}}":                      fmt.Sprintf(`{"Server": {"Version": "29.10.1", "Arch": %q}}`, architecture),
		"info --format {{json .}}":                         `{"Driver": "overlay2", "OSVersion": "24.04"}`,
	}[strings.Join(args, " ")]
	if !known {
		return refuse(125, "other orders:", args)
	}
	fmt.Println(said)
	return 0
}

// standForLoad takes the image of a file, under the name that the file gives it.
func standForLoad(args []string) int {
	if len(args) != 3 || !slices.Equal(args[:2], []string{"--quiet", "--input"}) {
		return refuse(125, "other orders:", args)
	}
	archive, err := os.Open(args[2])
	if err != nil {
		return refuse(1, err)
	}
	defer archive.Close()
	for files := tar.NewReader(archive); ; {
		file, err := files.Next()
		if err != nil {
			return refuse(1, err)
		}
		if file.Name != "manifest.json" {
			continue
		}
		var images []struct{ RepoTags []string }
		if err := json.NewDecoder(files).Decode(&images); err != nil || len(images) != 1 {
			return refuse(1, err, images)
		}
		keep(host+"bases/"+images[0].RepoTags[0], "")
		return 0
	}
}

// standForBuild takes a base only when it was brought. It gives the image under an
// identity of its own, and its tag is at once the one of another call.
func standForBuild(args []string) int {
	flags := flag.NewFlagSet("build", flag.ContinueOnError)
	call, file := flags.String("call", "", ""), flags.String("file", "", "")
	flags.Bool("quiet", false, "")
	flags.String("tag", "", "")
	outputs := []string{}
	flags.Func("output", "", func(output string) error { outputs = append(outputs, output); return nil })
	if err := flags.Parse(args); err != nil || flags.NArg() != 1 || flags.Arg(0) != "." && flags.Arg(0) != filepath.Dir(*file) {
		return refuse(125, err, args)
	}
	name := path.Base(path.Dir(*file))
	if *call != "" {
		says, planted := here(host + name + ".advice")
		if !planted {
			says = `{"warnings": null}`
		}
		fmt.Println(says)
		return map[bool]int{true: 1, false: 0}[planted]
	}
	text, _ := here(*file)
	base, there := brought(strings.TrimPrefix(strings.TrimSpace(text), "FROM "))
	if !there {
		return refuse(1, "the base is not here")
	}
	if flags.Arg(0) != "." { // of one line, so it holds what its base does
		name = base
	}
	if why, fails := here(host + name + ".fails"); fails {
		return refuse(1, why)
	}
	for _, output := range outputs {
		if to, ok := strings.CutPrefix(output, "type=tar,dest="); ok {
			if err := pack(to, host+name); err != nil {
				return refuse(1, err)
			}
		} else if output == "type=docker" {
			keep(host+"loaded/"+name, "")
		}
	}
	fmt.Println("sha256:" + name)
	return 0
}

// held gives what a file of an image holds.
func held(name string) (string, bool) {
	text, ok := here(name)
	if text == ofTheBuild {
		platform, _ := here(host + "platform")
		return here("dist/" + platform + "/" + path.Base(name))
	}
	return text, ok
}

// pack writes the files of an image as Docker does: folders too, and no name that
// begins with a slash.
func pack(to, from string) error {
	archive, err := os.Create(to)
	if err != nil {
		return err
	}
	files := tar.NewWriter(archive)
	err = fs.WalkDir(os.DirFS(from), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		if entry.IsDir() {
			return files.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: name + "/", Mode: 0o755})
		}
		text, _ := held(from + "/" + name)
		if err := files.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o755, Size: int64(len(text))}); err != nil {
			return err
		}
		_, err = io.WriteString(files, text)
		return err
	})
	return errors.Join(err, files.Close(), archive.Close())
}

// standForRun makes a container and starts it. The container stays as it is when
// this program is killed, and is removed at its end only when that was asked.
func standForRun(args []string) int {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	name, entry := flags.String("name", "", ""), flags.String("entrypoint", "", "")
	network, pull := flags.String("network", "bridge", ""), flags.String("pull", "missing", "")
	removes := flags.Bool("rm", false, "")
	if err := flags.Parse(args); err != nil || *network != "none" || *pull != "never" || *name == "" {
		return refuse(125, "other orders:", err, args)
	}
	image, byIdentity := strings.CutPrefix(flags.Arg(0), "sha256:")
	if _, loaded := here(host + "loaded/" + image); !loaded || !byIdentity {
		if image, byIdentity = brought(flags.Arg(0)); !byIdentity {
			return refuse(125, "no such image:", flags.Arg(0))
		}
	}
	container := host + "containers/" + *name
	if *removes {
		defer os.Remove(container)
	}
	keep(container, "created")
	if address, hangs := here(host + image + ".hangs"); hangs {
		call, err := net.Dial("tcp", address)
		if err == nil {
			_, err = io.ReadAll(call) // until the end of this program closes it
		}
		return refuse(1, err)
	}
	if text, ends := here(host + image + ".ends"); ends {
		code, err := strconv.Atoi(text)
		return refuse(code, "it ends", err)
	}
	switch asks := strings.Join(flags.Args()[1:], " "); {
	case *entry == "cat":
		text, ok := held(host + image + asks)
		fmt.Print(text)
		return map[bool]int{true: 0, false: 1}[ok]
	case *entry == "" && asks == "version --json":
		says, _ := here(host + image + ".says")
		fmt.Print(says)
		return 0
	case *entry == "" && strings.HasPrefix(asks, "version --check-release "):
		if is, _ := here(host + image + ".version"); asks != "version --check-release "+is {
			return refuse(1, "this program is", is)
		}
		return 0
	}
	if says, ok := here(host + "starts" + *entry); ok { // a code, a space and a text
		code, text, _ := strings.Cut(says, " ")
		fmt.Print(text)
		number, err := strconv.Atoi(code)
		if err != nil {
			return refuse(2, err)
		}
		return number
	}
	return refuse(2, "it knows no", args)
}
