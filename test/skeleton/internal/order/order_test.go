// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package order

import (
	"bytes"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func whole() Order {
	return Order{
		Version: Version, Gateway: netip.MustParseAddr("10.1.2.3"), User: "runner", Folder: "/home/runner",
		Variables: []string{"PATH=/usr/bin"}, Runner: []string{"/home/runner/run.sh"},
		Listener: "/home/runner/bin/Runner.Listener", Cache: "/cache", Wait: 60,
	}
}

func TestAnOrderArrivesAsItWasWritten(t *testing.T) {
	text, err := whole().Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Decode(text); err != nil || !reflect.DeepEqual(got, whole()) {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestAnOrderThatIsNotWholeIsRefused(t *testing.T) {
	for _, test := range []struct {
		name  string
		spoil func(*Order)
	}{
		{"another version", func(o *Order) { o.Version++ }},
		{"no gateway", func(o *Order) { o.Gateway = netip.Addr{} }},
		{"a gateway of IPv6", func(o *Order) { o.Gateway = netip.MustParseAddr("fd00::1") }},
		{"no user", func(o *Order) { o.User = "" }},
		{"a folder that is not whole", func(o *Order) { o.Folder = "home" }},
		{"no runner", func(o *Order) { o.Runner = nil }},
		{"a runner that is not whole", func(o *Order) { o.Runner[0] = "run.sh" }},
		{"a listener that is not whole", func(o *Order) { o.Listener = "Runner.Listener" }},
		{"a cache that is not whole", func(o *Order) { o.Cache = "cache" }},
		{"no time to wait", func(o *Order) { o.Wait = 0 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			o := whole()
			test.spoil(&o)
			if text, err := o.Encode(); err == nil {
				t.Errorf("it was written: %s", text)
			}
		})
	}
}

func TestWhatIsNotKnownIsRefused(t *testing.T) {
	text, err := whole().Encode()
	if err != nil {
		t.Fatal(err)
	}
	for name, one := range map[string]string{
		"a field":        strings.Replace(string(text), "{", `{"more":1,`, 1),
		"a second value": string(text) + "{}",
		"half a text":    string(text[:len(text)/2]),
	} {
		if _, err := Decode([]byte(one)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestAWordIsHeardAsItWasSaid(t *testing.T) {
	for _, word := range []Word{
		{Word: Ready, Runner: "2.339.1"},
		{Word: Lacks, Names: []string{"the program dockerd", "the user runner"}},
		{Word: Busy},
	} {
		var line bytes.Buffer
		if err := Say(&line, word); err != nil {
			t.Fatal(err)
		}
		if strings.Count(line.String(), "\n") != 1 || !strings.HasSuffix(line.String(), "\n") {
			t.Errorf("%q is not one line", line.String())
		}
		if got, err := Hear(line.Bytes()); err != nil || !reflect.DeepEqual(got, word) {
			t.Errorf("%+v, %v", got, err)
		}
	}
}

func TestALineHasALimit(t *testing.T) {
	long := Word{Word: Lacks, Names: []string{strings.Repeat("x", MaxLine)}}
	var out bytes.Buffer
	if err := Say(&out, long); err == nil || out.Len() > 0 {
		t.Errorf("%d bytes were said, %v", out.Len(), err)
	}
	if _, err := Hear([]byte(`{"word":"` + strings.Repeat("x", MaxLine) + `"}`)); err == nil {
		t.Error("a line over the limit was heard")
	}
}

func FuzzHear(f *testing.F) {
	for _, seed := range []string{`{"word":"ready","runner":"2.339.1"}`, `{"word":""}`, `[]`, `null`, `{"word":"busy","new":1}`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, line []byte) {
		if word, err := Hear(line); err == nil && word.Word == "" {
			t.Errorf("%q was heard as a word with no name", line)
		}
	})
}
