// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package controller

import (
	"github.com/rhobuild/runpool/v2/internal/compose"
	"github.com/rhobuild/runpool/v2/internal/runnerimage"
	"github.com/rhobuild/runpool/v2/internal/scalesets"
)

// ToDo says to a person what to do about a thing that has this code, beside what its message says. It is
// empty where the message says that too, and for a code that only a later version has.
func ToDo(code string) string {
	const (
		reaches = "see whether this machine reaches GitHub, and whether GitHub tells of a trouble of its own. The controller goes on trying"
		restart = " Then start the controller again with `" + compose.Up + " --force-recreate`: the jobs that run go on."
		reads   = " The controller reads the configuration when it starts."
	)
	return map[string]string{
		controllerStopped: "start the controller with `" + compose.Up + "`, and see in its log why when it ends again. If it does run, type this command as `" + compose.Run + " status`, which is on the network of the machine.",
		storeFailing:      "make room on the disk of the state, and see in the log of the controller what the state refuses. If that is not it, wait for the `uninstall` that is at work, or stop the controller that has a copy of this state.",
		loopStopped:       "start the controller again with `" + compose.Restart + "`, and see in its log why. The jobs that run go on.",
		loopFailing:       "mend what the message says. The controller goes on trying.",
		starting:          "see in the log of the controller what it waits for.",
		configInvalid:     "correct it, and see with `" + compose.Run + " doctor` whether it holds on this machine." + restart,

		diskLow:        "make room on that disk. `docker system df` says what the container engine keeps there.",
		diskUnmeasured: "mend the disk or the folder that the message names. The controller goes on measuring.",
		networksUnread: "see whether the container engine answers, as by `docker network ls`. The controller goes on asking.",

		scalesets.CredentialRefused: "give its file a secret that GitHub takes and that may manage the runners of that address, or correct the address: GitHub refuses one that is not there too. The controller reads the file again by itself." + reads,
		scalesets.GroupMissing:      "make that runner group at GitHub, or name another one in the configuration. The controller goes on looking for it." + reads,
		scalesets.PublicRepository:  "make the repository private at GitHub, or close the runner group there to public repositories. The controller asks again each hour, and `" + compose.Run + " doctor` at once. To have strangers run code on this machine, write `unsafePublicRepositories: true` in the entry of that address." + restart,
		scalesets.SetRefused:        "correct what GitHub says. The controller goes on asking for the scale set.",
		scalesets.SetOrphaned:       "give the configuration a credential that reaches that address." + restart + " With none Runpool gives the scale set up after about two weeks, and it stays at GitHub.",
		scalesets.GitHubFailing:     reaches + ".",
		sessionDown:                 reaches + ".",

		runnerFailing: "mend what the message says. The controller goes on trying.",
		runnerStuck:   "mend what the log of the controller names. It goes on trying.",
		gatewayFailed: "when the message says that the job goes on with no network, cancel it at GitHub and run it again, since no other gateway comes. Before that the controller goes on trying.",

		imagePending:                "see with `docker image ls --digests` whether this machine has it yet. Once it has, its check waits for room behind the jobs that run.",
		runnerEOLSoon:               "update Runpool, or give a profile that names this image one with a newer runner." + reads,
		runnerEOL:                   "update Runpool, or give a profile that names this image one with a newer runner." + reads,
		runnerimage.ImageMissing:    "see whether the name of the image is right, and whether its registry answers and takes the credential. The controller goes on trying." + reads,
		runnerimage.ImageRefused:    "build the image with what it lacks, or name another one in the configuration." + reads,
		runnerimage.ImageUnchecked:  "mend on this machine what the message says. The controller goes on trying.",
		runnerimage.StartFailing:    "mend what the log of the controller names. It goes on trying.",
		runnerimage.RegistryFailing: "see whether the registry answers and takes the credential. The image that this machine has goes on meanwhile.",
		runnerimage.ProfileInvalid:  "correct what the profiles give to their jobs, or the image." + reads,
	}[code]
}
