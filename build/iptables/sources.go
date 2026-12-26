// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package iptables builds the one static program that writes firewall
// rules, for the Docker inside a job and for the gateway alike. It builds
// it from the exact sources below, inside a build image named by digest and
// with no network, so that the same bytes come out wherever it runs.
package iptables

import (
	"debug/elf"
	"fmt"
	"strings"
)

// Source is one archive that the program is built from.
type Source struct {
	Name    string
	Version string
	URL     string
	// SHA256 is the checksum of the archive whose signature was verified.
	SHA256 string
	// Signer is the fingerprint of the key that signed the archive.
	Signer string
	// Licence is the identifier of what the archive is under, and Text the
	// file inside it that says so.
	Licence string
	Text    string
}

// Folder is the name of the folder that the archive opens into.
func (s Source) Folder() string { return s.Name + "-" + s.Version }

// Archive is the file name of the archive.
func (s Source) Archive() string { return s.URL[strings.LastIndexByte(s.URL, '/')+1:] }

// mirror is where the distribution Alpine keeps the archives that it builds
// from. It serves the same bytes on a day on which an author's own address
// does not answer.
const mirror = "https://distfiles.alpinelinux.org/distfiles/v3.24/"

// Sources are the archives in the order in which they are built: each one
// needs those before it.
func Sources() []Source {
	return []Source{
		{
			Name: "musl", Version: "1.2.6",
			URL:     "https://musl.libc.org/releases/musl-1.2.6.tar.gz",
			SHA256:  "d585fd3b613c66151fc3249e8ed44f77020cb5e6c1e635a616d3f9f82460512a",
			Signer:  "836489290BB6B70F99FFDA0556BCDB593020450F",
			Licence: "MIT", Text: "COPYRIGHT",
		},
		{
			Name: "libmnl", Version: "1.0.5",
			URL:     "https://www.netfilter.org/projects/libmnl/files/libmnl-1.0.5.tar.bz2",
			SHA256:  "274b9b919ef3152bfb3da3a13c950dd60d6e2bcd54230ffeca298d03b40d0525",
			Signer:  "37D964ACC04981C75500FB9BD55D978A8A1420E4",
			Licence: "LGPL-2.1-or-later", Text: "COPYING",
		},
		{
			Name: "libnftnl", Version: "1.3.1",
			URL:     "https://www.netfilter.org/projects/libnftnl/files/libnftnl-1.3.1.tar.xz",
			SHA256:  "607da28dba66fbdeccf8ef1395dded9077e8d19f2995f9a4d45a9c2f0bcffba8",
			Signer:  "8C5F7146A1757A65E2422A94D70D1A666ACF2B21",
			Licence: "GPL-2.0-or-later", Text: "COPYING",
		},
		{
			Name: "iptables", Version: "1.8.13",
			URL:     "https://www.netfilter.org/projects/iptables/files/iptables-1.8.13.tar.xz",
			SHA256:  "1afcd33da9e8f913ace6a2126788162e207e26f5d5e29c6573c0e581ffc58b99",
			Signer:  "8C5F7146A1757A65E2422A94D70D1A666ACF2B21",
			Licence: "GPL-2.0-only", Text: "COPYING",
		},
	}
}

// Names are what the one program is called by. It reads its own name to know
// what it is asked for.
func Names() []string {
	return []string{
		"iptables", "iptables-restore", "iptables-save",
		"ip6tables", "ip6tables-restore", "ip6tables-save",
	}
}

// Program is the file that the names point at.
const Program = "xtables-nft-multi"

// target is what one architecture has of its own.
type target struct {
	architecture string
	// image holds the compiler: buildpack-deps of Debian 13, by the digest of
	// its own manifest. The digest fixes the version of the compiler and of
	// every other package in it.
	image string
	// sha256 is the checksum of the finished program. A change of the recipe
	// gives another one, which is written here once two machines agree on it.
	sha256 string
	// machine is the name that ELF gives to the architecture, and triplet the
	// one that Debian gives to it.
	machine elf.Machine
	triplet string
}

var targets = []target{
	{
		architecture: "amd64",
		image:        "public.ecr.aws/docker/library/buildpack-deps@sha256:12b4d0a69e0002629fb1cafcbee44d46724901150c1c48730c80a7c3fc301032",
		sha256:       "0038f6a19dec820df5a6dcb68a5f1232c008ccec21744af01a00b0c69334b200",
		machine:      elf.EM_X86_64, triplet: "x86_64-linux-gnu",
	},
	{
		architecture: "arm64",
		image:        "public.ecr.aws/docker/library/buildpack-deps@sha256:a556c52e488a47b88cdde6468674482a942fdfa64fe73c759999e62ec7e021e7",
		sha256:       "8c974ed5079621b9611728f9dfa58ee185cb77512bd0c5cd7fa0323f813914ac",
		machine:      elf.EM_AARCH64, triplet: "aarch64-linux-gnu",
	},
}

func targetOf(architecture string) (target, bool) {
	for _, t := range targets {
		if t.architecture == architecture {
			return t, true
		}
	}
	return target{}, false
}

// Checksum is the SHA-256 that the program has to have wherever it is found,
// and says whether there is a program for the architecture.
func Checksum(architecture string) (sum string, ok bool) {
	t, ok := targetOf(architecture)
	return t.sha256, ok
}

// support are the texts, in the build image, of the licence of the one part
// that comes from it: the code that GCC puts in what it links.
var support = []string{"/usr/share/doc/gcc-14-base/copyright", "/usr/share/common-licenses/GPL-3"}

// Notice is the text that travels with the program: what it is made of, under
// which licence, and where the source of each part is.
func Notice() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s is linked from the parts below and from nothing else but the start and\n", Program)
	b.WriteString("support code of the compiler, GCC, which is GPL-3.0-or-later and whose runtime\n")
	b.WriteString("library exception covers this use. The texts of both are in licences/gcc.\n\n")
	b.WriteString("Each part is unmodified. Its source is the archive at the address, by its checksum.\n")
	fmt.Fprintf(&b, "The four and the recipe are in %s, which is given with this program.\n", PackName)
	for _, s := range Sources() {
		fmt.Fprintf(&b, "\n%s %s\n  licence: %s, in licences/%s\n  source:  %s\n  sha256:  %s\n",
			s.Name, s.Version, s.Licence, s.Name, s.URL, s.SHA256)
	}
	return b.String()
}
