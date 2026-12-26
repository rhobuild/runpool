# The state is one file that grows by forms

**Status:** accepted
**Date:** 2026-12-26

Replaces [SQLite driver](2026-08-11-sqlite-driver.md) in 2.0.0, and holds all of
it that stays. 1.x ships what that record says.

2.0.0 keeps its state in one file of SQLite, `state.db`, in the state volume. It
is the only part of Runpool that has to last. The file says whose it is and which
form its tables have. A new version moves it forward at its first start, after a
copy of it, and nothing moves it back.

## The driver

`modernc.org/sqlite`, SQLite carried over to Go. The programs stay static, and no
architecture needs a C compiler. It is held to the suite that the record of
2026-08-11 describes: commits that outlive a kill, writers that wait for each
other, a disk that is full. It and `modernc.org/libc` are one dependency: they
change together, and the suite runs again.

If it fails, `mattn/go-sqlite3` takes its place, with a C compiler in the build.
No package but the one of the store knows which driver there is.

## How the file is opened

What a connection asks for is in the address of the file, so that none is ever
without it. Each one asks for two things:

- `busy_timeout` of 5 seconds: it waits for another writer, and no longer.
- `temp_store=memory`: what SQLite sorts, or may have to undo, goes to no folder
  for temporary files. A container whose root is read-only may have none, or one
  that is smaller than the store. A form that changes every row takes memory of
  about twice the store for it.

Each one that writes asks for three more:

- `journal_mode=wal` and `synchronous=full`: what was told as done is there after
  a kill and after a power cut.
- `foreign_keys=1`: SQLite does not judge them unless it is asked. The move alone
  turns them off, and judges them itself.
- `_txlock=immediate`: a change waits before it reads, and not after, when what it
  read may be old.

A program has one connection. Every read and every write is in a transaction, and
each has a limit of 5 seconds. One controller holds the folder, by a lock that the
kernel lets go of when the program ends. The volume is of one host, since the log
of SQLite does not work between two.

The `application_id` of the file says that it is the state of Runpool, and its
`user_version` says its form. Both are read before anything is opened for
writing. A file with another mark is not ours and is not changed.

## How it grows

**A form is a file of SQL, and its number is its place.** The first makes the
tables, and each later one changes what the one before it made. A new store runs
them all. The queries are generated from the same files.

**One that a release had never changes.** A store says its form by a number alone,
so the number has to mean the same tables for ever. The changelog names each
release before its tag, and a test asks for the digest of the forms of each one
that is named there. Until 2.0.0 has its first candidate the first form may still
change.

**All the forms that a store lacks, and the new number, are one transaction.** So
the file has at each moment the whole form of one released version. If each form
were kept alone, a failure between two would leave a file that neither version
serves.

**The keys are off while the forms run, and are judged at the end.** SQLite makes a
table again by dropping it, and with the keys on that would empty or delete what
points at it. This is the order that
[SQLite's page](https://www.sqlite.org/lang_altertable.html#otheralter) gives.

**Only the controller moves a store,** at its start and with the lock held. A
command that meets a former form says so and changes nothing. One of the former
version that asks for no lock may be open meanwhile: each transaction asks for the
form again, and is refused when it is another.

**The move has no limit of time.** With one, a store that is large for its disk
could never move.

## The copy

Before a move to form N the store is copied to `before-form-N.db`, beside it.

- `VACUUM INTO` writes it, from one moment of the store, while the move holds the
  lock for writing. So the copy has all that was told as done. A copy of the bytes
  would lack what is still in the log.
- It is written under another name. It gets its own when it is of the right form,
  SQLite finds nothing wrong in it, and the disk has it. The store moves after
  that.
- **Each try writes it again.** When a move fails the store stays as it was, and
  the former version may serve for a week before the next try. The copy of the
  first try would lose that week.
- **One stays.** The next move that ends takes away the one before it, and one that
  is refused takes away its own, which would only fill the disk. A version leaves
  alone the copy of a form that it does not know.

A move needs room for the copy and for all that the forms write, which is in the
log first and then in the file. When they make every table again, that is almost
three times the store, beside it.

**To go back is to give the copy the name of the store.** The former version
refuses the store that was moved, and says which files to delete and which one to
rename when the copy is one that it can open. The log beside the store goes too: it
belongs to the file that leaves. What was done since the copy is lost, and there
is no way back that keeps it.

## The end

`uninstall` deletes the store last. The copies go first and `state.db` after all
the rest, so that one that was cut finds the store again and ends. The file of
the lock stays, because to delete it would let two programs hold two files of one
name.

## What changes from 1.x

| | 1.x | 2.0.0 |
| --- | --- | --- |
| The move | A transaction for each migration | One for all of them |
| A second try | A copy more, beside the first | The same copy, written again |
| The copies | They stay until a person deletes them, also after `uninstall` | One stays, and `uninstall` deletes it |
| Whether the schema is the known one | A digest inside the file | The number of the form, and the digest of each release in a test |
| A wait for another writer | 10 seconds | 5 seconds |

## What was considered

- **A library for migrations.** `golang-migrate` marks the database when a
  migration fails, and a person has to correct it and
  [force its version](https://github.com/golang-migrate/migrate/blob/master/FAQ.md).
  `goose` keeps the version in a table, and here it has to be known before
  anything is opened for writing. Neither makes the copy, and what they would
  save is a loop.
- **Forms that go back.** One that drops a column cannot give back what was in it.
- **To keep every copy.** Each is the whole store, on the disk that the caches of
  the jobs fill.
- **The backup API of SQLite.** It copies in steps while others write, which this
  move does not need, and also what was deleted.

## What is not verified

- 2.0.0 has one form, so no released version has moved a store yet. The tests move
  one by forms of their own, and kill the program while it judges the copy and at
  three points of the move.
- That a disk keeps what it said it has through a real power cut. The tests see
  that the program waits for it at the right moments.
