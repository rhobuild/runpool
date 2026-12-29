# An image is followed by its reference

- Date: 2026-12-28

## Status

Superseded by
[An image is followed, and tried again once its machine is well](2026-12-28-an-image-is-followed-and-tried-again-once-its-machine-is-well.md).

## Context

Each profile of version 2 names the image of its jobs, with a tag or a digest, or names none and has
the one of its release. A tag moves, a registry may refuse or be away, an image may be of gigabytes,
and a new one may be broken. The jobs of a profile must not wait for any of it while an image that
works is on the machine.

## Decision

- **What is followed is the reference,** the name as the configuration writes it. Profiles with one
  reference share one image. The reference of a release's own image is its repository alone, so the
  image of one release serves until that of the next one passed.
- **No job begins in an image that did not pass a check on that machine:** a runner that starts in it
  with no job. Which digest passed is in the row of the image, so a restart does not check that one
  again, and neither does another reference with the same digest. The rows are of one engine: when its
  ID or its architecture is another one, nothing of them has passed.
- **An image is checked as each of its profiles in turn, until it passes as one.** The size, the
  variables or the files of one profile may be what no runner can begin with, and that is no fault of
  the image. It fails when it failed as each one. A profile that it did not serve, though it passed as
  another, has none and says why.
- **What takes long goes on beside the loop,** each with a limit of its own: a minute for the question
  to a registry, two hours for a pull, a day for a check as one profile, with its wait for room. The
  loop alone changes the rows, and passes each minute whatever a registry does.
- **What was begun is finished first.** A tag is asked at the start and each hour, but not while its
  last digest is on its way. One that moves more often than an image is pulled and checked would
  otherwise never have a new one in force.
- **Only what is wrong with the image fails it:** the check says so, by an error of its own kind. After
  any other failure the image stays a candidate and is checked again.
- **The image before is the way back,** until a job finished in the one in force. It takes the place of
  that one after three failed starts in a row, and serves for it while the machine does not have it.
- **An image that failed is tried again after a day,** counted by the clock of the program, since that
  of the machine may be moved. One that a check refused is tried once at each start too: the variables
  and the files of its profiles are read there, and one of them may have been what was wrong.
- **What goes on failing comes less often:** after 30 seconds at first, and at last once an hour. A
  registry that was asked too often is asked for nothing of any image for an hour. A pull that a low
  disk ended takes the same room again, so it waits an hour, and then twice as long each time, up to a
  day.
- **A profile that names another reference has no image until that one passed.** The configuration says
  in what its jobs run, and an image that it no longer names is not that. It is read once, at the
  start, so it changes with a restart.
- **Runpool removes only what it pulled,** by the name that it pulled it by, once no runner is in it. An
  image that the machine had before, or that somebody gave a tag since, stays. When the first of these
  is gone, what is pulled in its place is Runpool's.

## Consequences

- The jobs of a profile whose image was changed wait at GitHub for as long as the new one is pulled and
  checked. The page of the configuration has to say so.
- An image passes by one profile, so nothing is known of the ones that come after it. That a profile was
  refused is kept until the program ends, since its variables or its files may be others at the next
  start. In both cases the starts of its own runners tell.
- Docker gives the kind of a refusal when the registry refuses at once, a text alone when it does so in
  the middle of a pull or when the image goes to the store of containerd, and never the time that the
  registry asks to wait. So that time is Runpool's own, and a limit that comes as a text is any other
  failure.
- The limit of a registry may be of one account, and its images wait for whichever login they have.
- An image is looked for on the machine in each pass, so one that somebody removed is missing for a
  minute at most before its pull begins. One of which the engine gives an error stays as it is, and
  holds up no other.

## Alternatives considered

| Way | Why not |
| --- | --- |
| Each profile follows its own image | One tag would be asked, pulled and checked once for each profile |
| A shared image is checked as every one of its profiles | Each check takes the room of a job, and one that passes says that the image serves |
| The former image serves a profile that names another one | A name with a mistake would leave the jobs in an image that the configuration does not name, and only the state would tell |
| The newest digest at once, in place of the one that is being checked | A tag that moves often would never have one in force |
