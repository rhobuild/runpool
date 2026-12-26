// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package strict

import "testing"

func TestWhatIsNotKnownIsRefused(t *testing.T) {
	for _, test := range []struct {
		name, text string
		taken      bool
	}{
		{"one value", `{"name":"a"}` + "\n", true},
		{"a field that is not known", `{"name":"a","more":1}`, false},
		{"a second value", `{"name":"a"}{}`, false},
		{"half a text", `{"name":`, false},
		{"nothing", "", false},
	} {
		var form struct {
			Name string `json:"name"`
		}
		if err := Decode([]byte(test.text), &form); (err == nil) != test.taken || test.taken && form.Name != "a" {
			t.Errorf("%s: %+v, %v", test.name, form, err)
		}
	}
}
