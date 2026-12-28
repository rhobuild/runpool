# The helper puts the files of a profile in their places

- Date: 2026-12-27

## Status

Accepted.

## Context

A profile gives variables and files to its jobs.
[What a job needs is copied into its container before it starts](2026-12-26-one-image-and-delivery-by-copy.md),
and that copy could put each file where it goes. But an engine follows the links that it finds in
an image, and does not say whose home a folder is in. A folder that it makes is root's, and then no
program of the job writes beside the file that it found there.

## Decision

- **The files are copied beside the order, and the order says where each one goes.** The helper puts
  them there after it has read who the user is, and before it looks for what a job needs and starts
  the Docker of the job and the runner. So a file may be a program that the image lacks.
- **Who the user is, the image says.** The configuration closes `/etc/passwd` and `/etc/group`,
  since whose a file is depends on them.
- **A file below the home of the user is his,** with each folder that is made for it there, and
  nobody else reads it. **Any other is root's, and whoever may enter its folder reads it.** Of its
  rights on the machine only one stays: that it may be run, by whoever may read it. The home is the
  variable `HOME` of the job, or what the image says of its user, and where that is a link, the
  folder that it leads to. The root of the file system is nobody's home.
- **A folder of the image that keeps the user from a file of his home stops the capsule.** The job
  would run without the file, and nothing would say so.
- **A file takes the place of what the image has there,** and is never written through it: what a
  link leads to and a file that has another name too stay as they are.
- **A folder on the way that is a link stops the capsule,** wherever it leads. So a file lies where
  its path says, and no link takes it into a place that the configuration closes.
- **A file that cannot be put stops the capsule before it asks for a credential,** and the reason
  names the file by its place.
- **A profile that hides what its image has stops the capsule as early,** by its `PATH` or by a file
  that nobody may run. The reason says that it is the profile, and what an image lacks by itself is
  told as a fault of the image.
- **A variable of the profile wins over the one of the image with its name,** in the runner and in
  the Docker of the job. What Runpool itself says to the runner wins over both.
- **What is in a file, and the value of a variable, is hidden from whatever prints it.** Neither is
  in a label, in the inspection of a container or in what Runpool itself says. The order has the
  variables, and root alone reads it and the copies of the files.

## Consequences

- **In an image where `/bin` is a link to `usr/bin`, a file for `/bin` is refused,** and the reason
  says where the link leads. A refusal may be lifted later, and a file that was put elsewhere in
  silence could not be told from one that was meant to be there.
- **A folder outside the home keeps the rights that the image gave it.** A file in one that is
  closed, such as `/etc/sudoers.d`, is read by root alone.
- **The configuration closes a place by its name.** Where an image has a link in that place, such as
  `/cache`, the folder that it leads to is open by its own name.
- **A job is root when it wants to,** so it reads the order, and each file and variable of its
  profile. Neither is a place for a secret.
- **What a program of the job says before it is ready is told as it says it,** and a value may be in
  it. Its Docker names the field of a `daemon.json` that is wrong, and its runner says why it gives
  no version.
- **The program beside a job links the type that hides a secret,** which is of this module and needs
  the standard library alone.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The copy puts each file in its place | A link of the image takes it elsewhere, and its folders are root's |
| The content inside the order | The order is read whole, so each capsule and the controller would hold every file of the profile in memory once more |
| The whole mode of the file on the machine | A file that its owner alone reads there would be read by nobody in the job, and who may read it follows from its place |
| To follow a link that stays in the root of the job | It leads to a place that nobody judged, such as the cache of the jobs or what the engine fills |
| The variables as those of the container | Whoever inspects the container reads them |
