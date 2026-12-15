# AGENTS.md

How to work in this repository. Read it before you change anything.

## What this is

The template a MemQL project is made from. A project is the repository of one
instance: the description of the instance, its settings and the instance's own
package.

## Commands

| Command | What it does |
|---|---|
| `make test` | Tests the starter and an instance made with it. Requires kubectl with Kustomize. |
| `make build` | Checks that the starter builds. |
| `make init` | Creates a new PROJECT_DIR from PROJECT_CONFIG (settings JSON) and IMAGE_PINS (the seven-image receipt). |

## Rules

1. **Tests first.** Bring or write the tests that define done, run them, and
   see them fail. Then add the smallest code that makes them pass. Never weaken,
   skip or delete a test to get a pass; a test that no longer applies is removed
   on purpose, and the commit message says why.
2. **A surgical move, not a copy.** Bring only what the task names, from a
   recorded source commit, with its tests. The commit message names the source
   repository, the commit and the paths.
3. **Nothing that does not belong.** The template is public: no client,
   company or person, and no address, account or secret of a real
   installation, is named in it. No file calls MemQL a database (the licence of
   TimescaleDB Community, which it runs on).
4. **One task, one branch, one worktree.** The branch is named
   `<task ID>-<short name>`. Touch only that task's files. Once the task has
   landed, remove the worktree and delete the branch here and on GitHub.
5. **Done means shown.** Run `make test` and show its output before you call a
   task done.
6. **History is public and permanent.** Commit with the account's GitHub
   no-reply address, never a private one. Never force-push: the rules of `main`
   refuse it.
7. **No workflows, no pull requests.** There are no GitHub workflows. Pull
   requests are off: a finished task is a branch, and only the owner's account
   lands it on `main`.
8. **Every command goes through make.** A command this file teaches is
   `make <target>`, and the Makefile has the target. A new command is a new
   target, added in the same change. `tests/repo/agents_md_make_test.go`
   fails otherwise.
9. **Tests sit by what they test.** A package's tests are in its folder. The
   test of the starter as a whole is in `tests/starter`, and the checks of
   this repository's own rules are in `tests/repo`. No Go file sits at the
   repository root: `tests/repo` fails otherwise.
