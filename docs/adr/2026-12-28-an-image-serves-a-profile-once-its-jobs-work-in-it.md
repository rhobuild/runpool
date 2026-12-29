# An image serves a profile once its jobs work in it

- Date: 2026-12-28

## Status

Accepted.

## Context

Each profile of version 2 names the image of its jobs, with a tag or a digest, or names none and has
the one of its release. A tag moves, a registry may refuse or be away, an image may be of gigabytes,
and a new one may be broken. The jobs of a profile must not wait for any of it while an image that
works is on the machine.

What a profile gives to its jobs may be what is broken: a variable or a file can keep Docker from
working in any image. It is read at the start of the controller, and may be another thing at the next
one. So may the controller, which puts its own programs in every job.

A pull or a check may also fail by the machine: its engine is away, its networks cannot be read, or its
disk is full. Whoever repairs that expects the jobs to begin, and they wait for the next try. A registry
counts what it is asked, so not each failure may be tried again at once.

## Decision

### Which image

- **What is followed is the reference,** the name as the configuration writes it. Profiles with one
  reference share one image. The reference of a release's own image is its repository alone, so the
  image of one release serves until that of the next one passed.
- **No job of a profile begins in an image that was not checked as that profile:** a runner of it begins
  there with no job, and [does what a job does](2026-12-28-an-image-is-tried-by-what-a-job-does-in-it.md).
  Each controller checks the image in force again. Which one that is stays in its row, so a restart pulls
  nothing.
- **A new image comes into force once it was checked as each profile,** and serves one. Until then the one
  before serves them all. When there is none before, it is in force as soon as it serves one. A tag that goes
  back to the image before brings that one in force by the same checks.
- **No profile loses its image by the machine.** One as which this machine could not check the new image goes
  on in the way back. While its jobs are not known to work there either, and do in the image in force, the new
  one waits.
- **One in which no job of any profile works stays out,** and its row says why: what it lacks before what a
  profile spoils, since a profile that is corrected does not mend the image. While the one before goes on
  no scale set has a word of it, so what the profiles spoil there is told to a person as `profile_invalid`.
- **The image before is the way back,** until a job finished in the one in force. It takes the place of
  that one after three failed starts in a row. It serves for it while the machine does not have it, and for
  a profile as which this machine could not check the one in force. It is checked as that profile then.
- **A profile that names another reference has no image until that one passed.** The configuration says
  in what its jobs run, and an image that it no longer names is not that. It is read once, at the
  start, so it changes with a restart.
- **The rows are of one engine:** when its ID or its architecture is another one, nothing of them has
  passed.
- **Runpool removes only what it pulled,** by the name that it pulled it by, once no runner is in it. An
  image that the machine had before, or that somebody gave a tag since, stays. When the first of these
  is gone, what is pulled in its place is Runpool's.

### How it is checked

- **The profiles of an image are checked one after another,** the smallest first. One that failed is tried
  again later, after each that failed less often, also in another image of the same reference. So one that takes
  long to fail holds up the first check of another one for its two tries, and not for its later ones. A new
  image and the way back wait until the one in force was tried once as each profile, and either may be what
  mends it.
- **A try has the least size that any profile has,** since no other job begins while it waits for its room.
  What does not work there may need more, so the next try of it has the size of its own profile, but only
  while that is [room to spare](2026-12-28-a-probe-takes-its-turn-or-room-to-spare.md). Else a large profile with one
  mistake would hold up the jobs of all the others at each of its tries, until a long one ended.
- **What worked is not tried again for whoever has the same.** The same digest with the same variables, files
  and limit of processes is one inside, whichever references and profiles have it. That is known for less than
  a day, and in memory alone: a hash of a variable in the state would let somebody try passwords against it.
  What failed is tried again for each, since the machine may be what was wrong.
- **A profile is at fault when its capsule says why no job works there, and one more try works,** right after
  it and in the same image, with nothing of the profile. Its scale sets close, and their rows name it as
  `config_invalid` with what a job could not do. The image serves the others. When the plain try fails too,
  what it says is of the image or of the machine. A file that cannot be read, or a size that never fits, is
  of the profile with no try.
- **An engine that does not answer says nothing of a profile,** and neither does a capsule that hangs or
  ends with no word. The image is checked again as that profile, and the one before serves it meanwhile.
  What was found before that of the profile, or of the image as that profile, holds until a check says more.
- **An image fails once it was refused as each of its profiles.** While a job of another profile works in it,
  the one that it was refused as gives less than that other. Its scale sets say as `config_invalid` what it
  lacks there, and nothing is said of the image. After a failure of any other kind a new image stays a
  candidate.
- **What is wrong stays in a row until the next controller has tried it,** since a scale set that is closed
  has to say why. That is by a try as this profile: trouble of the machine, and what was found as another
  profile, say nothing of it.
- **The machine itself is checked** [without waiting for any of this](2026-12-28-a-machine-is-checked-as-soon-as-an-image-is-in-force.md).

### What is tried again, and when

- **What takes long goes on beside the loop,** each with a limit of its own: a minute for the question
  to a registry, two hours for a pull, a day for a check as one profile, with its wait for room. The
  loop alone changes the rows, and passes each minute whatever a registry does.
- **What was begun is finished first.** A tag is asked at the start and each hour, but not while its
  last digest is on its way. One that moves more often than an image is pulled and checked would
  otherwise never have a new one in force.
- **An image that failed is tried again after a day,** counted by the clock of the program, since that
  of the machine may be moved. One that a check refused is tried once at each start too: another
  controller may ask an image for less.
- **What goes on failing comes less often:** after 30 seconds at first, and at last once an hour. A
  registry that was asked too often is asked for nothing of any image for an hour.
- **What the machine failed is tried again as soon as the machine is well,** without the rest of that
  wait. The machine is well once its engine answers again, or once any of
  [the causes for which it takes no jobs](2026-12-27-a-machine-takes-jobs-while-three-causes-say-so.md)
  is over. It need not take jobs by then: it takes none before it was checked, and that check needs an
  image.
- **The machine failed** each check, with the plain try, that says nothing of the image or of its profile,
  and each question to a registry in which the engine went away, or after which the engine does not even say
  what the machine has. All else is of the image, of its registry or of a profile, and keeps its wait.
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

## Consequences

- The jobs of a profile whose image was changed wait at GitHub for as long as the new one is pulled and
  checked. The page of the configuration has to say so.
- After each start the jobs wait until their inside was tried again, in the turn that all probes have. A
  machine with many images, or many profiles that give other things, takes a few minutes for each more.
- A profile that breaks with a new image alone is told as its own fault, though it worked in the one before.
  What it gives and what the image has do not go together, and its owner can correct either.
- What a capsule says may be of the machine, as when its Docker is too slow to answer. When that is over by
  the plain try, the profile is told as at fault until its next one, which comes 30 seconds later at first.
- A profile whose Docker needs more than the least size serves once its own is free at one of its tries, at
  last once an hour. Until then it is told as at fault, or its image as not checked, and the text says in which
  size that was. On a machine that is always full a larger size of the smallest profile brings it to serve.
- A profile that is at fault takes the room of the least job twice at each try, or once that of its own when
  nobody else waits for it.
- A profile that was corrected has the reason of before in the rows of its scale sets until its first try
  has ended.
- Docker gives the kind of a refusal when the registry refuses at once, a text alone when it does so in
  the middle of a pull or when the image goes to the store of containerd, and never the time that the
  registry asks to wait. So that time is Runpool's own, and a limit that comes as a text is any other
  failure.
- The limit of a registry may be of one account, and its images wait for whichever login they have.
- An engine that answers and makes no network or container tells nobody when it does again. On a machine
  that takes jobs, or that has no image in force, one whose check failed for that waits for up to an hour,
  unless the engine is started again, which is heard. After a restart the check of the machine fails for
  that too. It is made again within ten minutes, and once it passes the images are tried at once.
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
| An image that passed as one profile serves them all | The first job of another one would show that its variables or files break it |
| What passed holds for the next controller | It may bring other programs and other files, and the first jobs would show it |
| Jobs go on after a restart while their inside is tried | A mistake in what was just changed would fail each job that comes until the try has ended |
| A try in the size of its profile | After each start, and for each new digest of a tag, a large profile would hold the machine until enough jobs ended |
| To keep room for that size once the least one failed | The same for as long as a profile has a mistake, and nobody would be told of it before that room came |
| To refuse an image that breaks one profile | One mistake in one profile would hold every profile at an old image |
| The former image serves a profile that names another one | A name with a mistake would leave the jobs in an image that the configuration does not name, and only the state would tell |
| To try again once the machine takes jobs | It takes none before its check, which needs an image, so the first image of a machine would keep its wait |
| To try at each repair at once | A machine that comes and goes each minute would ask the registry each minute |
| A shorter wait for all | A check takes the room of a job, and a registry counts what it is asked |
| The newest digest at once, in place of the one that is being checked | A tag that moves often would never have one in force |
