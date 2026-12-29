// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package migration

import (
	"slices"

	"github.com/rhobuild/runpool/v2/internal/compose"
)

// Each step says what to do and, in lines of their own, what to type. The
// names are those of the compose file of 1.x until the step that writes the
// one of version 2.
const (
	stepRestoreFiles = `If RUNPOOL_IMAGE, compose.yaml or config.yaml is already that of version 2, put
   back the one of 1.x: the next steps need the three. A platform may run the
   project under a name of its own: this says which, and each docker compose below
   then needs -p with that name:

       docker compose ls --all`

	stepStop = `Stop the controller. It takes no new job, and those that run go on:

       docker compose stop controller`

	stepWaitForJobs = `Wait until this prints nothing. Each line is a job that still runs, or a runner
   that has none. Such a runner may never end by itself: when GitHub shows no job
   that runs on this machine, go on, and the step that takes 1.x out ends it. While the
   controller is stopped no jobTimeout ends a job: cancel at GitHub one that hangs.

       docker ps --filter label=io.runpool.role=capsule --format '{{.Names}}  {{.Status}}'`

	stepFindVolume = `Read the name of the volume, which the next steps call VOLUME. When
   RUNPOOL_STATE_DIR names a folder, it is what compose.yaml of 1.x mounts there,
   whatever this prints:

       docker volume ls --quiet --filter name=runpool-state`

	stepBackup = `To keep the history of 1.x, save the volume. The first command writes over no file
   that is there, and says so. When 1.x has run jobs since that file was made, give it
   another name and type both again. The second command has to print runpool.db and no
   error. When it does not, nothing was saved: delete runpool-1.x.tgz and type both again:

       (set -C; docker run --rm -v VOLUME:/state:ro busybox tar -czf - -C /state . > runpool-1.x.tgz)
       tar -tzf runpool-1.x.tgz | grep runpool.db`

	stepUninstall = `Take 1.x out. The first command deletes nothing: it says what would go, and
   prints ID. The second deletes the containers, the networks, the caches, the
   scale sets at GitHub and the history of 1.x. An attempt that waits for a lease
   is a job that 1.x took and did not begin: it may have to be run again at GitHub.
   Go on only when the second command says "uninstall complete". Until then type it
   again, since the volume alone knows what is left:

       docker compose run --rm controller uninstall --delete-scale-sets
       docker compose run --rm controller uninstall --confirm=ID --delete-scale-sets`

	stepRemoveVolume = `Remove the containers of 1.x that are stopped, and then its volume:

       docker compose down --remove-orphans &&
       docker volume rm VOLUME`

	stepRemoveStateFile = `Remove the state of 1.x from the volume. The state of version 2 is in the same
   volume and stays:

       docker run --rm -v VOLUME:/state busybox rm -f /state/runpool.db /state/runpool.db-wal /state/runpool.db-shm`

	// oldPaths is the part of stepTranslate for whoever left the paths of 1.x as they were by default. Docker
	// refuses each command of the new compose.yaml while a file that it mounts is not there, so this comes first.
	oldPaths = ` By default it looks for config.yaml
   and the folder secrets beside itself, and that of 1.x looked for config.yaml and the
   folder credentials in ../files/runpool. When these two were not set, move both beside
   it, the folder as secrets, or set them where RUNPOOL_IMAGE is set:

       RUNPOOL_CONFIG_PATH=../files/runpool/config.yaml
       RUNPOOL_CREDENTIALS_PATH=../files/runpool/credentials
`

	stepTranslate = `Put compose.yaml of version 2 in place.` + oldPaths + `
   While config.yaml is still that of 1.x, this writes the one of version 2 into another
   file, and says what to look at in it. It does nothing when that file has something
   already, such as your corrections. To have it written anew, delete it first:

       ` + compose.Migrate + `

   Look at that, keep the old file, and put the new one in its place. When 1.x ran by
   its variables and had no config.yaml, there is nothing to translate: write one for
   version 2, which says what takes the place of each variable that it still finds.`

	stepCheckFiles = `Check the new config.yaml, and that each file which it names can be read, such as that
   of a secret. Correct what this calls bad until it ends with 0. A warning may stay:

       ` + compose.Run + ` doctor --config-only`

	stepStart = `Start version 2. It begins with no history, and does not read the saved one:

       ` + compose.Up

	stepResume = `Put compose.yaml and config.yaml of version 2 back, and start it. It goes on
   from its own state:

       ` + compose.Up + ` --remove-orphans`

	stepRecreate = `Make the container again. It keeps the variables that it was made with, so to
   start the same one once more changes nothing:

       ` + compose.Up

	stepFixAccess = `Correct what keeps Runpool from looking into that folder, and start it again.
   What is in it decides the rest: when other steps come then, follow those alone.`
)

// uninstallSteps gives, in their order, the steps that take 1.x out and start version 2. KeepVolume is for
// a volume that has a store of version 2 as well. The cleanup comes where 1.x, which may need what it
// removes, runs no more, and version 2 has not run yet. The new files are checked after both, since that check
// ends with 1 while anything of 1.x is left, and looks then at no file that the new configuration names.
func uninstallSteps(keepVolume bool, cleanup ...string) []string {
	takeOut := []string{stepRestoreFiles, stepStop, stepWaitForJobs, stepFindVolume, stepBackup, stepUninstall}
	if keepVolume {
		return slices.Concat(takeOut, []string{stepRemoveStateFile}, cleanup, []string{stepResume})
	}
	return slices.Concat(takeOut, []string{stepRemoveVolume}, cleanup, []string{stepTranslate, stepCheckFiles, stepStart})
}
