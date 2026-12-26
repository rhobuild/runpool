// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package faults lists what the tests have to refuse. Each fault is a change of
// one place of the code that would break a promise of the program, with the test
// that sees it. go tool check plants each one and fails when its test passes.
//
// The list is public, so a fault that shows how to attack a version that people
// run does not go here before its correction is out.
package faults

// Fault is one wrong program, and the test that refuses it.
type Fault struct {
	// Name says what goes wrong for whoever uses the program.
	Name string
	// File is where it is planted, from the root and with slashes.
	File string
	// Old is there once, inside one function, and New takes its place.
	Old, New string
	// Test has to fail. A slash separates the names of its subtests.
	Test string
	// In is the folder of the test, when it is not the one of the file.
	In string
	// System is the only one whose computers have the test, as GOOS names it,
	// and is empty when all of them have it.
	System string
}

// List is what the tests refuse without a Docker host. Each file of this package
// adds its own faults to it, so a change that brings a new file touches no other.
var List []Fault

// Engine is what only a real engine shows, and its tests need a Docker host.
var Engine []Fault

// The files that have more than one fault.
const (
	bindings   = "internal/app/bindings.go"
	controller = "internal/app/controller.go"
	delivery   = "internal/app/delivery.go"
	monitor    = "internal/app/monitor.go"
	reconcile  = "internal/app/reconcile.go"
	runtime    = "internal/app/runtime.go"
	scheduler  = "internal/app/scheduler.go"
	capsule    = "internal/capsule/capsule.go"
	cleanup    = "internal/command/cleanup.go"
	doctor     = "internal/command/doctor.go"
	docker     = "internal/engine/docker/docker.go"
	leases     = "internal/lease/lease.go"
	sandbox    = "internal/netsandbox/netsandbox.go"
	socket     = "internal/app/opsocket.go"
	dns        = "internal/gateway/dns.go"
	proxy      = "internal/gateway/proxy.go"
)
