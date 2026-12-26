// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package secret

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// marked is looked for in all that is printed. It opens nothing.
const marked = "a-marked-text-of-this-test"

// TestNothingPrintsIt puts a secret in each kind of place that a structure may
// have for it, and writes it in each way that the program has. The same text as
// a string is written beside it: a way or a place that did not show that one
// would prove nothing of the secret.
func TestNothingPrintsIt(t *testing.T) {
	ways, seen := printers(t), map[string]bool{}
	for way, print := range ways {
		t.Run(way, func(t *testing.T) {
			for place, value := range inside(Hide(marked)) {
				if got := print(value); shows(got) {
					t.Errorf("%s: it shows the secret: %s", place, got)
				}
			}
			if got := print(Hide(marked)); !strings.Contains(got, hidden) {
				t.Errorf("it says %q; want %s, so that a reader knows that something is there", got, hidden)
			}
			if got := print(marked); !shows(got) {
				t.Errorf("a string is not found in %q", got)
			}
		})
		for place, value := range inside(marked) {
			seen[place] = seen[place] || shows(print(value))
		}
	}
	for place := range inside(marked) {
		if !seen[place] {
			t.Errorf("%s: no way shows a string that is there", place)
		}
	}
}

// TestEachMethodHidesIt, since a printer that is not fmt may ask for any of them.
func TestEachMethodHidesIt(t *testing.T) {
	text := Hide(marked)
	for method, print := range map[string]func() (string, error){
		"Format":   func() (string, error) { return fmt.Sprintf("%v", text), nil },
		"String":   func() (string, error) { return text.String(), nil },
		"GoString": func() (string, error) { return text.GoString(), nil },
		"LogValue": func() (string, error) { return text.LogValue().String(), nil },
		"MarshalText": func() (string, error) {
			got, err := text.MarshalText()
			return string(got), err
		},
	} {
		t.Run(method, func(t *testing.T) {
			if got, err := print(); err != nil || got != hidden {
				t.Errorf("got %q, %v; want %s", got, err, hidden)
			}
		})
	}
}

// A secret that comes in an answer is hidden from the first. One that was hidden
// when its document was written would pass for a text that opens nothing.
func TestASecretComesInAnAnswer(t *testing.T) {
	for name, test := range map[string]struct {
		answer string
		want   string
		read   bool
	}{
		"it is there":   {`{"token": "` + marked + `"}`, marked, true},
		"it is not":     {`{}`, "", true},
		"it was hidden": {`{"token": "` + hidden + `"}`, "", false},
		"it is no text": {`{"token": {"of": "` + marked + `"}}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			var kept struct{ Token Text }
			err := json.Unmarshal([]byte(test.answer), &kept)
			if (err == nil) != test.read || !kept.Token.Equal(Hide(test.want)) {
				t.Errorf("it gave another secret, or the error %v", err)
			}
			if err != nil && shows(err.Error()) {
				t.Errorf("the error shows the secret: %v", err)
			}
		})
	}
}

func TestASecretIsComparedByItsText(t *testing.T) {
	for _, test := range []struct {
		name string
		a, b Text
		same bool
	}{
		{"the same text", Hide(marked), Hide(marked), true},
		{"another of its length", Hide("one"), Hide("two"), false},
		{"the beginning of it", Hide(marked), Hide(marked[:5]), false},
		{"none", Hide(marked), Text{}, false},
		{"none and an empty one", Text{}, Hide(""), true},
	} {
		if got := test.a.Equal(test.b); got != test.same {
			t.Errorf("%s: equal = %t; want %t", test.name, got, test.same)
		}
	}
}

// TestThereIsASecretOrThereIsNone: a value that nobody set is an empty secret and
// no fault.
func TestThereIsASecretOrThereIsNone(t *testing.T) {
	for want, text := range map[string]Text{marked: Hide(marked), "": {}} {
		if got := text.Reveal(); got != want || text.IsZero() != (want == "") {
			t.Errorf("it holds %q and is zero = %t; want %q", got, text.IsZero(), want)
		}
	}
	if !Hide("").IsZero() {
		t.Error("an empty text is taken for a secret")
	}
}

// inside puts a value in each kind of place that a structure may have for it.
func inside[T any](value T) map[string]any {
	return map[string]any{
		"alone":                  value,
		"by its address":         &value,
		"an open field":          struct{ Field T }{value},
		"a private field":        struct{ field T }{value},
		"the address in a field": struct{ Field *T }{&value},
		"a map":                  map[string]T{"key": value},
		"a list":                 []T{value},
		"a field of any type":    struct{ Field any }{value},
		"a structure in another": struct{ Field struct{ field T } }{struct{ field T }{value}},
	}
}

// printers are the ways in which the program writes a value.
func printers(t *testing.T) map[string]func(any) string {
	encoded := func(encode func(any) ([]byte, error)) func(any) string {
		return func(value any) string {
			text, err := encode(value)
			if err != nil {
				t.Errorf("%T: %v", value, err)
			}
			return string(text)
		}
	}
	logged := func(handler func(*strings.Builder) slog.Handler) func(any) string {
		return func(value any) string {
			var log strings.Builder
			slog.New(handler(&log)).Info("a line", "value", value)
			return log.String()
		}
	}
	all := map[string]func(any) string{
		"JSON":       encoded(json.Marshal),
		"YAML":       encoded(yaml.Marshal),
		"a log":      logged(func(log *strings.Builder) slog.Handler { return slog.NewTextHandler(log, nil) }),
		"a JSON log": logged(func(log *strings.Builder) slog.Handler { return slog.NewJSONHandler(log, nil) }),
		"fmt.Sprint": func(value any) string { return fmt.Sprint(value) },
		"an error":   func(value any) string { return fmt.Errorf("it failed: %v", value).Error() },
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "% x", "%d", "%40v"} {
		all[verb] = func(value any) string { return fmt.Sprintf(verb, value) }
	}
	return all
}

// shows says whether a text has the marked one, as it is or by its bytes.
func shows(text string) bool {
	text = strings.ToLower(text)
	for _, form := range []string{marked, fmt.Sprintf("%x", marked), fmt.Sprintf("% x", marked),
		strings.ToLower(base64.StdEncoding.EncodeToString([]byte(marked)))} {
		if strings.Contains(text, form) {
			return true
		}
	}
	return false
}
