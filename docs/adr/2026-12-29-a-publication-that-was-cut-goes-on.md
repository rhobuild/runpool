# A publication that was cut goes on

- Date: 2026-12-29

## Status

Accepted.

## Context

A release writes in three places: the registry, the attestations and the releases of GitHub. No
transaction joins them, and a job may end between any two calls, or before it hears the answer to
one. A part that is public is pulled at once. With immutable releases GitHub locks the tag and the
files of a release when it is published, and never lets another one have that tag, even when the
first is deleted. So a release that is half published cannot be put right under its own version.

GitHub starts a failed job again with the same commit, the same files of the jobs before it and a
new approval, for 30 days.

## Decision

- **One job writes, in six steps, and what everybody sees comes last:**
  1. the tag of the version is annotated, verified by GitHub and on the commit of the run;
  2. the image is pushed by its digest;
  3. one attestation names the image and each file;
  4. a draft of the release gets the files and the text of the changelog;
  5. the image gets its tag, which is the version with no `v`;
  6. the draft is published.
- **Each step looks before it writes, and again after.** What is there with the same digest is done,
  and with another digest it stops the release. So the job is started again after any cut, and
  nobody puts anything right by hand. Before the first write it looks at all six, so that what would
  stop the last one is told while nothing is public.
- **No step is done again before a new look.** The client of the registry sends again by itself what
  failed: a push by digest and a tag of an image on the same digest have the same end when they are
  sent twice. GitHub refuses a second file of one name. A draft is another matter:
  GitHub takes two of one tag. So the oldest that the job made is kept, and its others are deleted.
  The draft of a person is left as it is.
- **Immutable releases are on for this repository,** so that what was published stays as it was
  attested.
- **No tag moves.** There is no `latest` and no `2`: whoever installs names a version or a digest.
- **The program names no commit to GitHub when it makes the release.** GitHub refuses that to the
  token of a job when the workflows of the commit are not those of `main` now. With no tag there it
  would make one on `main`, so the program looks at the tag once more right before it publishes.
- **GitHub's `actions/attest` makes the attestation,** between two calls of the program: the first
  gives it the list of digests, and the second does not go on until GitHub has the attestation. One
  list is one attestation, so it is there whole or not at all. A second one of the same files does
  no harm.
- **The attestation is kept by GitHub alone,** and not in the registry too. That would need a login
  that leaves the credential in a file, and a tag that is no version.
- **The program is `tools/publish`, a module of its own.** Its client of the registry is
  `go-containerregistry`, which is then no dependency of what ships. The credential is in its
  environment and nowhere else.

## Consequences

- A release that nobody published after 30 days needs the next version: its job cannot start again.
- A release that is published and lacks something is never completed: the next version is.
- `gh attestation verify` finds the attestation of an image at GitHub. Its option
  `--bundle-from-oci` finds none.
- The look at an attestation reads what it says and does not verify its signature. A job after this
  one, and whoever installs, verify it with `gh attestation verify`.
- [A release is proved on the machines of
  GitHub](2026-12-27-a-release-is-proved-on-the-machines-of-github.md) holds until a workflow calls
  this program: it says how the two images of version 1 are published.

## Alternatives considered

| Form | Why not |
| --- | --- |
| The library of Sigstore in the program, for the attestation | It links more than eight times the modules that the client of the registry does, in the job that may write, for what GitHub's own action does. GitHub says that attestations are meant to be made with that action |
| An attestation for each file | A cut leaves some of them, and each one is one more thing to look for |
| One job for each step | Each needs the approval, and a right to write that lasts longer |
| `crane` or `docker push`, started by the program | Both take the credential from a file, and tell their errors in words alone |
| A client of the registry written here | The exchange of the token, the upload in parts and the tries are what a library that many use does already |
| The library in the module of the product | Its updates and alerts would be read as those of what ships |
| To publish first, and then to write the tag of the image | For a while the release would name an image that nobody can pull by its version, and a cut would leave it so |
