// Command runpool is the Runpool controller and operations CLI.
package main

import (
	"os"

	"github.com/rhobuild/runpool/v2/internal/legacy/command"
	"github.com/rhobuild/runpool/v2/internal/version"
)

// capsuleImage is the immutable capsule artifact paired with this
// controller. Development builds use a local tag; release builds stamp the
// registry reference of the capsule that was built with them, by its digest.
var capsuleImage = "runpool-capsule:dev"

func main() {
	os.Exit(command.Run(os.Args[1:], command.BuildInfo{
		Info:         version.Read(),
		CapsuleImage: capsuleImage,
	}))
}
