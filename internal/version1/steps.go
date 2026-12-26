// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: 2026 Rhobuild

package version1

// Each step says what to do and, in lines of their own, what to type. The
// names are those of the compose file of 1.x until the step that writes the
// one of version 2.
const (
	putBack = `If RUNPOOL_IMAGE, compose.yaml or config.yaml is already that of version 2, put
   back the one of 1.x: the next steps need the three.`

	stop = `Stop the controller. It takes no new job, and those that run go on:

       docker compose stop controller`

	wait = `Wait until this prints nothing. Each line is a job that still runs, or a runner
   that has none yet. The step that takes 1.x out ends whatever is left:

       docker ps --quiet --filter label=io.runpool.role=capsule`

	find = `Read the name of the volume, which the next steps call VOLUME:

       docker volume ls --quiet --filter name=runpool-state`

	save = `To keep the history of 1.x, save the volume. The second command has to print
   runpool.db, or nothing was saved:

       docker run --rm -v VOLUME:/state:ro busybox tar -czf - -C /state . > runpool-1.x.tgz
       tar -tzf runpool-1.x.tgz | grep runpool.db`

	uninstall = `Take 1.x out. The first command deletes nothing: it says what would go, and
   prints ID. The second deletes the containers, the networks, the caches, the
   scale sets at GitHub and the history of 1.x:

       docker compose run --rm controller uninstall --delete-scale-sets
       docker compose run --rm controller uninstall --confirm=ID --delete-scale-sets`

	removeVolume = `Remove the containers of 1.x that are stopped, and then its volume:

       docker compose down --remove-orphans
       docker volume rm VOLUME`

	removeFile = `Remove the state of 1.x from the volume. The state of version 2 is in the same
   volume and stays:

       docker run --rm -v VOLUME:/state busybox rm -f /state/runpool.db /state/runpool.db-wal /state/runpool.db-shm`

	remap = `If this machine will use userns-remap, turn it on in Docker now, and not
   before. It hides the images, containers and volumes that Docker already has.`

	write = `Put compose.yaml of version 2 in place. While config.yaml is still that of 1.x,
   this says what changes in it:

       docker compose run --rm runpool doctor --config-only

   Then write config.yaml for version 2.`

	start = `Start version 2. It begins with no history, and does not read the saved one:

       docker compose up -d`

	goOn = `Put compose.yaml and config.yaml of version 2 back, and start it. It goes on
   from its own state:

       docker compose up -d --remove-orphans`
)

// Steps gives, in their order, the steps from 1.x to version 2. Beside is for a
// volume that has a store of version 2 as well, which has to stay.
func Steps(beside bool) []string {
	if beside {
		return []string{putBack, stop, wait, find, save, uninstall, removeFile, goOn}
	}
	return []string{putBack, stop, wait, find, save, uninstall, removeVolume, remap, write, start}
}
