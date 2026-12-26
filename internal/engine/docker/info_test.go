package docker

import (
	"strings"
	"testing"
)

func TestParseSwapTotal(t *testing.T) {
	got, err := parseSwapTotal(strings.NewReader("MemTotal: 16384 kB\nSwapTotal: 4096 kB\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got != 4<<20 {
		t.Fatalf("swap total = %d; want %d", got, 4<<20)
	}
}

func TestParseSwapTotalRejectsMissingOrMalformedValues(t *testing.T) {
	for _, input := range []string{
		"MemTotal: 16384 kB\n",
		"SwapTotal: unknown kB\n",
		"SwapTotal: 4096 MB\n",
	} {
		if _, err := parseSwapTotal(strings.NewReader(input)); err == nil {
			t.Errorf("parseSwapTotal(%q) succeeded; want error", input)
		}
	}
}

// TestAnOptionOfSecurityIsReadByItsName: the path of a profile may have the name
// of another option in it.
func TestAnOptionOfSecurityIsReadByItsName(t *testing.T) {
	for _, c := range []struct {
		options []string
		want    bool
	}{
		{[]string{"name=seccomp,profile=builtin", "name=rootless"}, true},
		{[]string{"name=seccomp,profile=builtin", "name=apparmor"}, false},
		{[]string{"name=seccomp,profile=/etc/rootless.json"}, false},
	} {
		if got := hasOption(c.options, "rootless"); got != c.want {
			t.Errorf("%q has the option rootless: %v; want %v", c.options, got, c.want)
		}
	}
}
