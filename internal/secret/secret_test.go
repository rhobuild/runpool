// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package secret

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// marked is looked for in all that is printed. It opens nothing.
const marked = "a-marked-text-of-this-test"

// TestNothingPrintsIt, alone or inside another value. Of a field that is not exported fmt asks no
// method, and prints what it finds there.
func TestNothingPrintsIt(t *testing.T) {
	text := Hide(marked)
	type private struct{ field Text }
	for _, value := range []any{text, &text, private{text}, struct{ Field any }{&private{text}}, map[string]Text{"key": text}} {
		var printed strings.Builder
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "% x", "%d"} {
			fmt.Fprintf(&printed, verb+"\n", value)
		}
		slog.New(slog.NewTextHandler(&printed, nil)).Info("a line", "value", value)
		slog.New(slog.NewJSONHandler(&printed, nil)).Info("a line", "value", value)
		if err := json.NewEncoder(&printed).Encode(value); err != nil {
			t.Error(err)
		}
		for _, form := range []string{marked, fmt.Sprintf("%x", marked), fmt.Sprintf("% x", marked)} {
			if strings.Contains(printed.String(), form) {
				t.Errorf("a %T shows the secret:\n%s", value, &printed)
			}
		}
	}
	if got := fmt.Sprintf("%v %s %s", text, text.String(), text.GoString()); got != "[hidden] [hidden] [hidden]" {
		t.Errorf("it says %q, so a reader does not know that something is there", got)
	}
}

// TestASecretComesInAnAnswer, and is hidden from the first. One that was hidden when its document
// was written would pass for a text that opens nothing.
func TestASecretComesInAnAnswer(t *testing.T) {
	for answer, want := range map[string]string{
		`{"token": "` + marked + `"}`: marked, `{}`: "", `{"token": "[hidden]"}`: "refused", `{"token": {"of": "` + marked + `"}}`: "refused",
	} {
		var kept struct{ Token Text }
		err := json.Unmarshal([]byte(answer), &kept)
		if (err != nil) != (want == "refused") || err == nil && kept.Token.Reveal() != want {
			t.Errorf("%s gave %q, %v", answer, kept.Token.Reveal(), err)
		}
		if err != nil && strings.Contains(err.Error(), marked) {
			t.Errorf("the error shows the secret: %v", err)
		}
	}
}

func TestASecretIsComparedByItsText(t *testing.T) {
	text := Hide(marked)
	if !text.Equal(Hide(marked)) || text.Equal(Hide(marked[:5])) || text.Equal(Text{}) || !(Text{}).Equal(Hide("")) {
		t.Error("two secrets are not compared by their texts")
	}
	if text.IsZero() || !Hide("").IsZero() || !(Text{}).IsZero() {
		t.Error("an empty text is taken for a secret, or a secret for none")
	}
}
