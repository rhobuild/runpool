// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package protocol

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

func whole() Order {
	return Order{
		Version: Version, Gateway: netip.MustParseAddr("10.1.2.3"), User: "1001:123", Folder: "/home/runner",
		Variables: []string{"PATH=/usr/bin"}, Runner: []string{"/home/runner/run.sh"},
		Listener: "/home/runner/bin/Runner.Listener", Cache: "/cache", Wait: 60,
	}
}

func TestAnOrderArrivesAsItWasWritten(t *testing.T) {
	text, err := whole().Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(text)
	if err != nil || !reflect.DeepEqual(got, whole()) {
		t.Errorf("%+v, %v", got, err)
	}
	if got.Patience() != time.Minute {
		t.Errorf("60 seconds are %s", got.Patience())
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
			text, err := json.Marshal(o) // as one who does not look would write it
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Decode(text); err == nil {
				t.Errorf("it was read: %s", text)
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
