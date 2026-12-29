// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

// Package compose has the commands that an operator types in the folder of the Compose file of Runpool, for
// every text of the program that tells him to type one. The program is in an image, in no folder of a PATH, so
// its own name starts nothing on his machine.
package compose

// service is the name that the Compose file gives to the controller.
const service = "runpool"

const (
	// Up makes the container of the controller and starts it. One that runs goes on as it is while the Compose
	// file and the image are the same, and does not read a configuration that has changed.
	Up = "docker compose up -d"
	// Restart has a controller that runs begin anew, and read its configuration again. Where no container of it
	// is left, this does nothing and still ends with 0.
	Restart = "docker compose restart " + service
	// Down removes the container, and keeps the volume of the state. One that is only stopped may be started
	// again by Docker, when Docker itself starts.
	Down = "docker compose down"
	// Run comes before the words of a command, which gets a container of its own. So it also works while no
	// controller runs.
	Run = "docker compose run --rm " + service
	// Migrate writes the configuration of version 2 into a file of its own. It does nothing when that file has
	// something already, such as what somebody corrected in it. It has no terminal, which would mix into the
	// file what is told beside it.
	Migrate = "test ! -s config-2.yaml && docker compose run --rm -T " + service + " migrate > config-2.yaml"
)
