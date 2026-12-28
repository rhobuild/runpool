# An image is followed, and tried again once its machine is well

- Date: 2026-12-28

## Status

Superseded by
[An image serves a profile once its jobs work in it](2026-12-28-an-image-serves-a-profile-once-its-jobs-work-in-it.md).

## Context

Each profile of version 2 names the image of its jobs, with a tag or a digest, or names none and has
the one of its release. A tag moves, a registry may refuse or be away, an image may be of gigabytes,
and a new one may be broken. The jobs of a profile must not wait for any of it while an image that
works is on the machine.

A pull or a check may also fail by the machine: its engine is away, its networks cannot be read, or its
disk is full. Whoever repairs that expects the jobs to begin, and they wait for the next try. A registry
counts what it is asked, so not each failure may be tried again at once.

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
  registry that was asked too often is asked for nothing of any image for an hour.
- **What the machine failed is tried again as soon as the machine is well,** without the rest of that
  wait. The machine is well once its engine answers again, or once any of
  [the causes for which it takes no jobs](2026-12-27-a-machine-takes-jobs-while-three-causes-say-so.md)
  is over. It need not take jobs by then: it takes none before it was checked, and that check needs an
  image.
- **The machine failed** each check that says nothing of the image or of its profiles, and each question
  to a registry in which the engine went away, or after which the engine does not even say what the
  machine has. All else is of the image or of its registry, and keeps its wait.
- **What a registry did not give is asked for again once the engine began again.** A proxy, a server of
  names or a certificate of Docker is changed by starting it again, and Docker tells of a wrong one as of a
  registry that fails. What a repair of any other kind ends says nothing of a registry.
- **A machine that comes and goes has a registry asked no more often than that.** The first try that it
  brings forward comes at once. Each later one waits 30 seconds after the last, and at last an hour,
  until one goes well.
- **A pull that a low disk ended waits an hour,** and then twice as long each time, up to a day, since it
  takes the same room again. After the first one nobody knows yet whether the pull is what filled the
  disk, so the next comes once there is room. After any of them one comes once the disk has a tenth more
  free than it had as each of them began. That is the disk of the images: another one that is low, as that
  of the volumes, ends no pull.
- **An image whose pulls fill its disk is told by itself, 10 minutes after the last one.** The disk is low
  only while the image is pulled, so between two pulls nothing else says why its jobs wait.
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
- An engine that answers and makes no network or container tells nobody when it does again. An image whose
  check failed for that waits for up to an hour, unless the engine is started again, which is heard.
- Docker tells of a disk that was full in the middle of a pull by a text alone, as of a registry that
  fails. When that comes before a look at the disks finds it low, the image waits for up to an hour,
  also once there is room.
- The room of a pull is counted in bytes. An image whose pulls ended twice for want of inodes waits its
  time, also once the disk has them again, unless it has a tenth more bytes too.
- A registry that fails by itself is asked once more, too, when the engine begins again. That counts as one
  of the tries that a repair brings forward.
- What the operating system has of a proxy or of names may be corrected without starting the engine again.
  Nobody hears of that, and the image keeps its wait.
- An image is looked for on the machine in each pass, so one that somebody removed is missing for a
  minute at most before its pull begins. One of which the engine gives an error stays as it is, and
  holds up no other.

## Alternatives considered

| Way | Why not |
| --- | --- |
| Each profile follows its own image | One tag would be asked, pulled and checked once for each profile |
| A shared image is checked as every one of its profiles | Each check takes the room of a job, and one that passes says that the image serves |
| The former image serves a profile that names another one | A name with a mistake would leave the jobs in an image that the configuration does not name, and only the state would tell |
| To try again once the machine takes jobs | It takes none before its check, which needs an image, so the first image of a machine would keep its wait |
| To try at each repair at once | A machine that comes and goes each minute would ask the registry each minute |
| A shorter wait for all | A check takes the room of a job, and a registry counts what it is asked |
| The newest digest at once, in place of the one that is being checked | A tag that moves often would never have one in force |
