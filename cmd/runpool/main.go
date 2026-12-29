// Command runpool is the Runpool controller and operations CLI.
package main

import (
	"os"

	"github.com/rhobuild/runpool/v2/internal/legacy/command"
	"github.com/rhobuild/runpool/v2/internal/version"
)

// capsuleImage is the capsule of a tier that names none: a tag of this computer,
// since this tree makes no capsule to pair with its controller.
var capsuleImage = "runpool-capsule:dev"

func main() {
	os.Exit(command.Run(os.Args[1:], command.BuildInfo{
		Info:         version.Read(),
		CapsuleImage: capsuleImage,
	}))
}
