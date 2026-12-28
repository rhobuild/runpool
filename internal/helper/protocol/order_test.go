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

func TestAnOrderThatIsPrintedShowsNoVariableOfTheProfile(t *testing.T) {
	document, err := json.Marshal(whole())
	if err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{fmt.Sprintf("%v %+v %#v", whole(), whole(), whole()), string(document)} {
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
		{"a gateway of IPv6", func(o *Order) { o.Gateway = netip.MustParseAddr("fd00::1") }},
		{"no user", func(o *Order) { o.User = "" }},
		{"no time to wait", func(o *Order) { o.Wait = 0 }},
		{"a variable with no form", func(o *Order) { o.Overrides[0] = secret.Hide(mark) }},
		{"a file to a place that is not whole", func(o *Order) { o.Files[1].To = "etc/a" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			o := whole()
			test.spoil(&o)
			if text, err := o.Encode(); err == nil || strings.Contains(err.Error(), mark) {
				t.Errorf("it was written: %s, %v", text, err)
			}
		})
	}
}

// TestWhatIsNotKnownIsRefused, and a later version by its number, and not by the first
// thing in it that this one does not know.
func TestWhatIsNotKnownIsRefused(t *testing.T) {
	text, err := whole().Encode()
	if err != nil {
		t.Fatal(err)
	}
	for one, want := range map[string]string{
		strings.Replace(string(text), "{", `{"more":1,`, 1): `unknown field "more"`,
		string(text) + "{}":                             "more than one value",
		`{"more":1,"gateway":["10.1.2.3"],"version":2}`: "version 2, and this helper takes 1",
	} {
		if _, err := Decode([]byte(one)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s is refused with %v", one, err)
		}
	}
}
