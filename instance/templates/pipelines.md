# Hosted pipeline

One dispatcher runs the steps that the repository of one package declares, here
`{{.HostedPipeline.Package}}`. It starts a run only after the package's owner
has confirmed it in the instance. Every step is a Job of its own in the
namespace `{{.Namespace}}-jobs`, which has no network. A run never publishes a
site. The owner sees the result in the instance, and nothing is sent by email
or Discord.

`make generate` writes this folder from `project.json` and `image-pins.json`.
An operator applies the two files by hand. Keep them out of the Argo CD
application. The other pages and the SQL files named here are in MemQL/OS, in
`pipelines/`.

## Set up

1. Check that the cluster enforces network policies and that the instance has a
   good backup. Deploy the package once, for the dispatcher reads what the
   instance saved of it. Label the nodes for the Jobs with
   `memql.io/pipeline-pool=builds`, and give them a taint with the same key and
   value and the effect NoSchedule.
2. Apply `isolation.yaml`. Run nothing else in `{{.Namespace}}-jobs`.
3. Apply `hosted_queue.sql` and then `hosted_notifications.sql` in one
   transaction, as the owner of the instance's schema.
   `hosted_notifications.md` lists what the API may do with the new tables.
4. Make a login for the dispatcher. `hosted.md` lists the few rights it gets.
   Check that it reaches no other data. Put it into the secret
   `pipeline-queue` in `{{.Namespace}}`, with the files that `hosted.md` names.
5. Apply `worker.yaml` and wait until it is ready. Then sync the instance.
6. Let the owner confirm one run. Check that its result is there, that no Job is
   left, and that the public site is unchanged.

## Upgrade

Let every run finish first, with its clean-up, and let nobody start another one
until the end. Then apply the new `worker.yaml`, wait until it is ready, and
sync the instance. The API, the workbench and the dispatcher have to agree on
the image of the steps, so change it in `project.json` only. The dispatcher
keeps its records in `pipeline-worker` on the instance's volume. Leave them
there.

## Go back

Let nobody start a new run, and wait until the queue is empty. Then restore the
earlier `project.json` and `image-pins.json` together, run `make generate`, and
apply the files as in an upgrade. Keep the records and the tables. If a run was
cut off, follow "Recover interrupted work" in `hosted.md` first, and never count
an uncertain step as done.

To stop the pipeline for good, scale the dispatcher down once the queue is
empty. Then take `hostedPipeline` out of `project.json`, run `make generate`,
delete this folder, and sync the instance.
