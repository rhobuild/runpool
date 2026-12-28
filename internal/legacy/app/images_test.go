package app

import "testing"

// Development may select a local capsule image. A release carries the
// digest it was proved with and refuses a runtime replacement.
func TestCapsuleImageResolution(t *testing.T) {
	fromEnv := func(k string) string {
		if k == "RUNPOOL_CAPSULE_IMAGE" {
			return "runpool-capsule:local-test"
		}
		return ""
	}
	img, err := CapsuleImage(fromEnv, "runpool-capsule:dev")
	if err != nil {
		t.Fatal(err)
	}
	if img != "runpool-capsule:local-test" {
		t.Errorf("with the override set, image = %q; want the override", img)
	}
	img, err = CapsuleImage(func(string) string { return "" }, "runpool-capsule:dev")
	if err != nil {
		t.Fatal(err)
	}
	if img != "runpool-capsule:dev" {
		t.Errorf("without override or lock entry, image = %q; want the dev tag", img)
	}

	release := "ghcr.io/rhobuild/runpool/capsule@sha256:" +
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	img, err = CapsuleImage(func(string) string { return release }, release)
	if err != nil || img != release {
		t.Fatalf("release image = %q, %v; want stamped digest", img, err)
	}
	if _, err := CapsuleImage(fromEnv, release); err == nil {
		t.Fatal("a runtime override replaced the release capsule image")
	}
	if _, err := CapsuleImage(func(string) string { return "" }, "ghcr.io/rhobuild/runpool/capsule:v1"); err == nil {
		t.Fatal("a mutable release capsule reference was accepted")
	}
}
