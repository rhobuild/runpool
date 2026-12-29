// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package translate

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rhobuild/runpool/v2/internal/config"
	"github.com/rhobuild/runpool/v2/internal/config/document"
	"github.com/rhobuild/runpool/v2/internal/config/scalar"
	"github.com/rhobuild/runpool/v2/internal/migration"
)

// fields are those of a configuration of 1.x, by their paths, each with why version 2 has none for
// it. One with nothing here has a place there, or is told by what looks for it.
var fields = map[string]string{
	"apiVersion":                          "",
	"kind":                                "there is one kind of file",
	"instance.name":                       "an instance gets a name of its own, which the state has",
	"host.topology":                       "the reserve and the runner groups are always written, and nothing else hangs on it",
	"host.reserve.cpu":                    "",
	"host.reserve.memory":                 "",
	"host.reserve.swap":                   "",
	"host.reserve.freeDisk":               "",
	"scheduling.parallelism":              noLimit,
	"scheduling.retryBudget":              "a start that fails is tried again after a wait, and no number ends that",
	"targets[].id":                        "nothing names an entry of targets",
	"targets[].url":                       "",
	"targets[].credential":                "",
	"targets[].cache.enabled":             "",
	"targets[].cache.generation":          "it began a cache anew, and version 2 begins with none of those of 1.x",
	"targets[].runnerGroup":               "",
	"targets[].tiers[].tier":              "",
	"targets[].tiers[].scaleSetName":      "",
	"credentials[].id":                    "",
	"credentials[].type":                  "",
	"credentials[].filePermissions":       "",
	"credentials[].tokenEnv":              "",
	"credentials[].tokenFile":             "",
	"credentials[].clientID":              "",
	"credentials[].installationID":        "",
	"credentials[].privateKeyEnv":         "",
	"credentials[].privateKeyFile":        "",
	"tiers[].id":                          "",
	"tiers[].parallelism":                 noLimit,
	"tiers[].resources.cpu":               "",
	"tiers[].resources.memory":            "",
	"tiers[].resources.swap":              "",
	"tiers[].resources.pids":              "",
	"tiers[].jobTimeout":                  "",
	"tiers[].capsuleImage":                "",
	"cache.storage.mode":                  "a cache is always a volume",
	"cache.global.maxManagedBytes":        "",
	"cache.global.highWatermarkPercent":   byItself,
	"cache.global.lowWatermarkPercent":    byItself,
	"cache.global.softEmergencyFreeBytes": "",
	"cache.global.hardEmergencyFreeBytes": "reserve.freeDisk is the one limit of the disk",
	"cache.defaults.repositoryMaxBytes":   "",
	"cache.defaults.unusedTTL":            "",
	"retention.leaseHistory":              "",
	"observability.log.format":            "",
	"observability.log.level":             "",
	"observability.metrics.enabled":       "there are no metrics",
	"network.profile":                     "",
	"network.ipv6":                        "a job never has IPv6",
	"network.dns.mode":                    "a job always asks its gateway for names",
	"network.allowPrivateCIDRs[]":         "",
	"network.denyCIDRs[]":                 "",
}

const (
	noLimit  = "only the room beside the reserve says how many jobs run at once"
	byItself = "cacheVolumes.maxSize is the one size that the volumes have together"
)

// old is a configuration of 1.x as it was written.
type old struct {
	given   map[string]document.Value // all that says something, by its path, which is empty for the whole
	wrong   document.Problems
	lacking document.Problems
}

// open reads a file of 1.x. Its error is document.Problems, with all that is wrong.
func open(name string, data []byte) (*old, error) {
	var names []string
	for path := range fields {
		names = append(names, strings.Split(strings.ReplaceAll(path, "[]", ""), ".")...)
	}
	top, err := document.Read(name, data, names)
	if err != nil {
		return nil, err
	}
	o := &old{given: map[string]document.Value{"": top}}
	for _, one := range top.Inside() {
		o.take(one)
	}
	switch version, is := o.given["apiVersion"]; {
	case !is:
		return nil, document.Problems{{Place: top.Place, Field: "apiVersion", What: "it is not here, and one of 1.x has " + migration.APIVersion}}
	case version.Text() == config.APIVersion:
		return nil, document.Problems{{Place: version.Place, Field: version.Field, What: "the file is of version 2 already"}}
	case version.Text() != migration.APIVersion:
		return nil, document.Problems{{Place: version.Place, Field: version.Field, What: "one of 1.x has " + migration.APIVersion}}
	}
	return o, nil
}

var number = regexp.MustCompile(`\[[0-9]+\]`)

// form is the path of a value with no number of an item, as the table has it.
func form(v document.Value) string { return number.ReplaceAllString(v.Field, "[]") }

// take keeps a value and all that it has inside. A field with nothing written in it is one that is
// not there, as for 1.x.
func (o *old) take(v document.Value) {
	kind := document.Kind("")
	for path := range fields {
		switch rest, is := strings.CutPrefix(path, form(v)); {
		case !is:
		case rest == "":
			kind = document.Text
		case strings.HasPrefix(rest, "."):
			kind = document.Mapping
		case strings.HasPrefix(rest, "[]"):
			kind = document.List
		}
	}
	switch {
	case kind == "":
		o.refuse(v, "1.x has no such field")
	case v.Kind() == document.Nothing && !strings.HasSuffix(v.Field, "]"):
	case v.Kind() != kind:
		o.refuse(v, fmt.Sprintf("1.x takes a %s here", kind))
	default:
		o.given[v.Field] = v
		for _, inside := range v.Inside() {
			o.take(inside)
		}
	}
}

func (o *old) refuse(v document.Value, what string) {
	o.wrong = append(o.wrong, document.Problem{Place: v.Place, Field: v.Field, What: what})
}

// lacks refuses what only the whole of the file shows. 1.x never served with such a file, and to translate
// it would lose a part of it or make one up.
func (o *old) lacks(v document.Value, what string) {
	o.lacking = append(o.lacking, document.Problem{Place: v.Place, Field: v.Field, What: what})
}

// refused gives all that is wrong. What the whole of the file shows is told when nothing else is, which
// may be why it seems so.
func (o *old) refused() document.Problems {
	all := o.wrong
	if len(all) == 0 {
		all = o.lacking
	}
	all.Sort()
	return all
}

// ids gives the id of each entry of a list, by which the others of the file name it.
func (o *old) ids(list string) (all []string) {
	for _, of := range o.items(list) {
		id := says(o, of+".id", "", name)
		switch {
		case id == "":
			o.lacks(o.given[of], "it has no id")
		case slices.Contains(all, id):
			o.refuse(o.given[of+".id"], "another one has this id")
		}
		all = append(all, id)
	}
	return all
}

// unused refuses each entry of a list whose id no target has in this field.
func (o *old) unused(list, field string) {
	named := map[string]bool{}
	for _, v := range o.given {
		if form(v) == field {
			named[v.Text()] = true
		}
	}
	for _, of := range o.items(list) {
		if id, is := o.given[of+".id"]; is && !named[id.Text()] {
			o.lacks(id, "no target names it")
		}
	}
}

// items gives the path of each thing that a list has.
func (o *old) items(list string) (paths []string) {
	for _, one := range o.given[list].Inside() {
		if _, is := o.given[one.Field]; is {
			paths = append(paths, one.Field)
		}
	}
	return paths
}

// Gone is a field of the old file that version 2 does not have.
type Gone struct {
	Field string
	Lines []int
	Why   string
}

func (g Gone) String() string {
	return g.Field + ", line " + strings.ReplaceAll(strings.Trim(fmt.Sprint(g.Lines), "[]"), " ", ", ") + ": " + g.Why
}

func (o *old) gone() (all []Gone) {
	at := map[string]int{}
	for _, v := range o.inOrder() {
		field := form(v)
		i, is := at[field]
		switch {
		case fields[field] == "":
			continue
		case !is:
			i = len(all)
			at[field], all = i, append(all, Gone{Field: field, Why: fields[field]})
		}
		all[i].Lines = append(all[i].Lines, v.Place.Line)
	}
	return all
}

func (o *old) inOrder() (all []document.Value) {
	for _, v := range o.given {
		all = append(all, v)
	}
	slices.SortFunc(all, func(a, b document.Value) int {
		return cmp.Or(cmp.Compare(a.Place.Line, b.Place.Line), cmp.Compare(a.Place.Column, b.Place.Column))
	})
	return all
}

// says gives what a field says, or what 1.x has for one that is not there. A zero is for 1.x as if
// the field were not there.
func says[T comparable](o *old, field string, absent T, read func(string) (T, error)) T {
	v, is := o.given[field]
	if !is {
		return absent
	}
	one, err := read(v.Text())
	if err != nil {
		o.refuse(v, err.Error())
	}
	if err != nil || one == *new(T) {
		return absent
	}
	return one
}

// word reads one of the words that a field may have, of which the first is what it says when it is
// not there.
func (o *old) word(field string, words ...string) string {
	return says(o, field, words[0], func(text string) (string, error) {
		if text != "" && !slices.Contains(words, text) {
			return "", errors.New("it has to be " + strings.Join(words, " or "))
		}
		return text, nil
	})
}

// zeros are those before another digit, which 1.x passes over in a size and in a number of processors.
var zeros = regexp.MustCompile(`^0+([0-9])`)

func processors(text string) (scalar.Processors, error) {
	return scalar.ParseProcessors(zeros.ReplaceAllString(text, "$1"))
}

// whole reads a number as the library of 1.x does: 1_000 is a thousand, 010 is eight, 0x10 is sixteen
// and 1.9 is one.
func whole(text string) (int64, error) {
	plain := strings.ReplaceAll(text, "_", "")
	if n, err := strconv.ParseInt(plain, 0, 64); err == nil {
		return n, nil
	}
	if n, err := strconv.ParseFloat(plain, 64); err == nil && n >= 0 && n < math.MaxInt64 {
		return int64(n), nil
	}
	return scalar.ParseWhole(text) // which says why it is none
}

// yes reads the words that the library of 1.x takes for a yes or a no.
func yes(text string) (bool, error) {
	switch strings.ToLower(text) {
	case "true", "yes", "y", "on":
		return true, nil
	case "false", "no", "n", "off":
		return false, nil
	}
	return scalar.ParseBool(text) // which says why it is neither
}

// span reads a time as Go does, with a fraction and in any order.
func span(text string) (time.Duration, error) {
	if d, err := time.ParseDuration(text); err == nil && d >= 0 {
		return d, nil
	}
	return scalar.ParseDuration(text) // which says why it is none
}

func addresses(text string) (netip.Prefix, error) {
	one, err := netip.ParsePrefix(text)
	if err != nil || !one.Addr().Is4() || one != one.Masked() {
		return netip.Prefix{}, errors.New("it has to be a range of IPv4 from its first address on, as in 10.0.5.0/24")
	}
	return one, nil
}

var nameForm = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

// name reads what 1.x takes for the name of anything.
func name(text string) (string, error) {
	if text != "" && !nameForm.MatchString(text) {
		return "", errors.New("it has to be small letters from a to z, digits and hyphens, at most 64, with no hyphen at either end")
	}
	return text, nil
}

func file(text string) (string, error) {
	if text != "" && (!path.IsAbs(text) || path.Clean(text) != text) {
		return "", errors.New("it has to be the whole path of a file, with no // and no . or .. in it")
	}
	return text, nil
}

func asWritten(text string) (string, error) { return text, nil }
