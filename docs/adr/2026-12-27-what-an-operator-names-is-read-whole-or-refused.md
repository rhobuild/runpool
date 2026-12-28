# What an operator names is read whole or refused

- Date: 2026-12-27

## Status

Accepted.

## Context

An operator puts the configuration on the machine, and beside it the files that he wants in the jobs
of a profile. What stands at such a path may be something else: Docker makes a folder where a file
that it has to mount is missing, a pipe holds whoever opens it, and somebody may write a file while
it is read. From 2.0.0 on a refusal may leave and none is added.

## Decision

- **The configuration is `/etc/runpool/config.yaml`, or the file that `--config` names.** No
  variable of the environment says where it is, or anything that it says.
- **A variable of Runpool 1.x that is still set stops the start,** also when it is empty or in other
  capitals. It is known by its name. Its value is neither looked at nor told, since one of them is a
  token.
- **A variable by which 1.x finds its configuration or its state is a sign of it, as its file is.**
  Its state may be in a folder where version 2 does not look. So the steps that take 1.x out are
  told while the volume has no state of version 2.
- **All that keeps Runpool from starting is told at once:** what 1.x left, with the steps to go on,
  and then what is wrong with the file. When the state volume cannot be looked at, what else was
  found is told beside that, and only the steps that depend on the volume wait.
- **The files for jobs are in the folder `files` beside the configuration, and a wrong one closes
  the profiles that have it and no other.** The refusal has its line in the configuration, and
  neither its name nor anything that is in it.
- **Only a regular file is read, and only when it did not change meanwhile.** No pipe and no device
  is waited for, on the way to it either.
- **There are three limits:** 1 MiB for a file, 16 MiB for what a profile copies into each capsule,
  where a file counts at every place that it has, and 64 MiB for the different files of all the
  profiles, each of which Runpool holds once.
- **A link in the folder is followed when it is relative and stays there,** as those that Kubernetes
  makes do. Nothing that leads out is read, and no link with a whole path, wherever it leads. The
  configuration and the folder itself may be links to anywhere, since whoever starts Runpool names
  them.
- **A file with a private key in it is refused, when the key says that it is one:** PEM of any type,
  OpenPGP, SSH, PuTTY, age, minisign, signify, WireGuard and JSON Web Key. It is found wherever it
  stands, in UTF-16 too, and in base64 that was applied once or twice, in one line or in many.
- **A refusal opens no more than it has to.** It tells the one file or the first folder whose mode
  closes the way, and what opens that alone, or says that no mode is the cause.

## Consequences

- **The 64 MiB bound the memory that Runpool needs for these files, and the 16 MiB the time to copy
  them** in the minutes that a capsule has to get ready. What is larger belongs in the image of the
  jobs. A limit may grow in any version, and never shrink.
- **The profile that goes over the 64 MiB is closed, in the order of the configuration.** It takes
  no room from those that come after it.
- **A key that does not say that it is one is not found,** such as one in DER, in PKCS #12 or in an
  archive, and neither is a password or a token. The folder is no place for a secret, since every
  job of the profile can read what is in it.
- **A file that only quotes the beginning of a key is refused too.** Nothing asks whether what
  follows is whole.
- **A file that somebody stops writing halfway is read as it is.** Whoever writes one beside a
  Runpool that starts puts it there whole, by a rename. Two files of one profile may still be of two
  versions of the folder, when it changes at that moment.

## Alternatives considered

| Form | Why not |
| --- | --- |
| To warn of a variable of 1.x and go on | The operator believes that what it says is in force, and may never read the warning |
| To refuse every variable that begins with `RUNPOOL_` | Other programs may have names of that form, and Runpool could not say what takes the place of one |
| To refuse every link | Kubernetes mounts each file as a link inside its folder |
| One limit for each file and none for a profile | A profile may name thousands of files, and each of its capsules would get them all |
| One limit for a profile and none for all | Each profile would add its files to the memory of Runpool, and a short configuration may have many |
| To follow a link with a whole path that leads back to the folder | In a container that path is another one than on the machine where the link was made |
| To name `chmod a+r` and `chmod a+x` whatever the cause is | A folder on the way may be somebody's home, and neither changes an access list or what a security module says |
