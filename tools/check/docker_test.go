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
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// The stand-in of Docker keeps in this folder of the planted tree what an engine
// has: a file for each container, network and volume, and for each image that was
// loaded or brought.
const host = "engine/"

// thisCommit is the one that the stand-in of git gives.
const thisCommit = "1111111111111111111111111111111111111111"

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

// standForGo makes the image of a clone, which is the one of its tree unless another is
// planted, and gives all else to the true command.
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
	if strings.Join(args, " ") != "run ./tools/build image" {
		return refuse(2, "other orders:", args)
	}
	cache := os.Getenv("GOCACHE")
	if _, err := os.Stat(cache); cache == "" || !errors.Is(err, fs.ErrNotExist) {
		return refuse(2, "the build cache is not a new one:", cache)
	}
	if _, err := os.Stat("dist/other"); err == nil {
		return ends(errors.Join(os.RemoveAll(built), os.Rename("dist/other", built)))
	}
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
	case "pull":
		image, platform := args[len(args)-1], strings.Join(args[2:len(args)-1], " ")
		if has, brought := here(host + "bases/" + image); brought && has != platform {
			return refuse(1, "cannot overwrite digest", image)
		}
		keep(host+"bases/"+image, platform)
		return 0
	case "load":
		return standForLoad(args[1:])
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
	if _, there := here(host + "bases/" + flags.Arg(0)); !there {
		return refuse(125, "no such image:", flags.Arg(0))
	}
	container := host + "containers/" + *name
	if *removes {
		defer os.Remove(container)
	}
	keep(container, "created")
	if address, hangs := here(host + "hangs"); hangs {
		call, err := net.Dial("tcp", address)
		if err == nil {
			_, err = io.ReadAll(call) // until the end of this program closes it
		}
		return refuse(1, err)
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
