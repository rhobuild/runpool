// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rhobuild/runpool/v2/internal/secret"
)

func whole() Order {
	return Order{
		Version: Version, Gateway: netip.MustParseAddr("10.1.2.3"), User: "1001:123", Folder: "/home/runner",
		Variables: []string{"PATH=/usr/bin"}, Runner: []string{"/home/runner/run.sh"},
		Listener: "/home/runner/bin/Runner.Listener", Cache: "/cache", Wait: 60,
		Overrides: []secret.Text{secret.Hide("PATH=/bin"), secret.Hide("GIVEN=" + mark), secret.Hide("EMPTY=")},
		Files:     []File{{From: "/runpool/files/0", To: "/etc/a", Execute: true}, {From: "/runpool/files/1", To: "/etc/b"}},
	}
}

// mark is in a variable of the profile, and in nothing that is told of it.
const mark = "a-mark-of-the-value"

func TestAnOrderArrivesAsItWasWritten(t *testing.T) {
	text, err := whole().Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(text)
	if want := []string{"PATH=/usr/bin", "PATH=/bin", "GIVEN=" + mark, "EMPTY="}; !slices.Equal(got.AllVariables(), want) {
		t.Errorf("the variables are %q, and not %q", got.AllVariables(), want)
	}
	want := whole()
	want.Overrides, got.Overrides = nil, nil // Two hidden texts are never equal to this comparison.
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if got.Patience() != time.Minute {
		t.Errorf("60 seconds are %s", got.Patience())
	}
}

// TestAnOrderThatIsPrintedShowsNoVariableOfTheProfile, by itself or in a value that hides it.
func TestAnOrderThatIsPrintedShowsNoVariableOfTheProfile(t *testing.T) {
	inside := struct{ order Order }{whole()}
	document, err := json.Marshal(whole())
	if err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{fmt.Sprintf("%v %+v %#v", whole(), whole(), whole()), fmt.Sprintf("%v %+v %#v", inside, inside, inside), string(document)} {
		if strings.Contains(shown, mark) || !strings.Contains(shown, "/home/runner") {
			t.Errorf("it is printed as %s", shown)
		}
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
		{"a variable with no form", func(o *Order) { o.Overrides[0] = secret.Hide(mark) }},
		{"a variable with no name", func(o *Order) { o.Overrides[0] = secret.Hide("=" + mark) }},
		{"a file from nowhere", func(o *Order) { o.Files[1].From = "" }},
		{"a file to a place that is not whole", func(o *Order) { o.Files[1].To = "etc/a" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			o := whole()
			test.spoil(&o)
			if text, err := o.Encode(); err == nil || strings.Contains(err.Error(), mark) {
				t.Errorf("it was written: %s, %v", text, err)
			}
			text, err := json.Marshal(written{Order: o, Overrides: o.plain()}) // as one who does not look would write it
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Decode(text); err == nil || strings.Contains(err.Error(), mark) {
				t.Errorf("it was read: %s, %v", text, err)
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

// TestAnOrderOfALaterVersionIsNamed by its version, and not by the first thing
// in it that this one does not know.
func TestAnOrderOfALaterVersionIsNamed(t *testing.T) {
	_, err := Decode([]byte(`{"more":1,"gateway":["10.1.2.3"],"version":2}`))
	if err == nil || !strings.Contains(err.Error(), "version 2") {
		t.Errorf("it is refused with %v", err)
	}
}
