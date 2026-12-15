# Artifact Storage, Backups, and Monitoring

This is the deployment checklist for preserving Ganji uploads and recovering
the app if a disk, database, or provider fails. Storage, backups, and monitoring
are separate responsibilities: a persistent disk prevents deploys from
discarding files, but it does not by itself provide a complete backup or alert
you to failures.

## How Ganji stores uploaded artifacts today

Ganji stores artifact metadata and each file's storage key in PostgreSQL. The
file contents are stored separately through the backend's `Storage`
interface. The only configured implementation today is `Local`, which writes
files to the backend server's filesystem. `STORAGE_PATH` selects the directory;
the default is `./uploads`.

The backend creates the directory if needed. That does **not** make its
filesystem persistent. If the hosting platform replaces the instance and its
filesystem is ephemeral, uploaded files can disappear while their database
records remain.

## Option A: one backend instance with a persistent disk

This is the simplest deployment path and does not require a storage-backend
code change.

1. Attach a persistent volume to the **backend API service**, not just the
   frontend.
2. Choose a mount path, for example `/var/data`.
3. Configure the backend environment variable:

   ```env
   STORAGE_PATH=/var/data/uploads
   ```

4. Deploy and upload a small test artifact.
5. Download it, restart or redeploy the backend, then download it again. Do not
   rely on the setup until this persistence check succeeds.
6. Configure a separate backup for the volume (see below).

On Render, a persistent disk can be attached to a paid web service. Only files
under its mount path persist. A disk is available to one service instance;
the service cannot scale to multiple instances while using that disk, and
deploys can briefly interrupt service. Render currently takes daily disk
snapshots and retains them for seven days, but those snapshots are not an
off-site backup. Review Render's current
[persistent disk documentation](https://render.com/docs/disks), including its
[limitations](https://render.com/docs/disks#disk-limitations-and-considerations)
and [snapshot behavior](https://render.com/docs/disks#disk-snapshots).

On a VPS, use a mounted data directory that is separate from the application
checkout, and set `STORAGE_PATH` to a directory on that mounted disk. The same
rule applies: confirm that your chosen deployment process never replaces that
data directory.

Keep the API to one instance when using local storage. In addition to files
being local to that instance, Ganji's current rate limiter is process-local.

## Option B: object storage for multiple instances

An S3-compatible private bucket (for example, a provider's S3-compatible
object-storage service) is a better fit when you need multiple API instances or
want uploads independent of the API server's disk.

Ganji's `Storage` interface is designed to allow another backend, but an
S3-compatible implementation is **not currently included or configured**.
This option requires a code change and deployment configuration for the bucket
endpoint, bucket name, region, and a least-privilege service credential. Keep
the bucket private; artifact downloads should continue to go through Ganji's
authorization checks.

Enable the provider's object versioning or another independent backup method.
Versioning can help recover overwritten or deleted objects, but it is not a
substitute for a tested restore process.

## Back up both PostgreSQL and artifact files

Ganji needs both the database rows and the matching file contents. A database
backup alone may restore artifact records whose files are missing. A file
backup alone may leave files with no corresponding deal or artifact records.

For a production deployment:

- Use managed PostgreSQL backups with point-in-time recovery if your database
  provider offers it. Otherwise, schedule encrypted PostgreSQL backups and copy
  them to storage outside the database host.
- Back up the artifact volume to a separate provider/account or region. For
  object storage, use versioning or a separate backup destination.
- Keep backups for a defined retention period and protect them with
  access-controlled credentials.
- Arrange backups so the process can actually read the source files. A separate
  worker or one-off job may not be able to access a volume attached to the API
  service; check the hosting provider's volume-sharing limits.
- Back up production configuration secrets separately in a secure secrets
  manager. In particular, retain `PREIMAGE_ENCRYPTION_KEY`: without the key
  that encrypted existing preimages, restoring the database alone will not make
  them usable.

The app does not currently run database or artifact backup jobs for you.
Provider snapshots, scheduled database backups, and off-site artifact backups
must be configured as part of deployment.

## Test recovery before relying on backups

Perform a restore rehearsal in a separate test environment before using the
system with real users:

1. Create a test deal and upload a small artifact.
2. Record the expected artifact and verify it downloads.
3. Restore a database backup and its corresponding artifact backup into an
   isolated environment.
4. Confirm the deal and artifact record are present and that the file
   downloads successfully through Ganji.
5. Record how long recovery took and update the runbook if any manual step was
   unclear.

Do not test a recovery by overwriting production data. If database and file
backups are taken at different times, verify that all files referenced by the
restored database are present.

## Monitor availability and storage

At minimum, configure alerts for:

- The frontend and backend becoming unreachable or returning sustained errors.
- PostgreSQL connection failures, storage capacity, and backup failures.
- Artifact disk or bucket capacity and file upload/download failures.
- LNbits/LND connectivity and repeated webhook failures.
- Production secrets or configuration missing after a deploy.

Ganji's `GET /health` checks PostgreSQL and LNbits, and returns `503` if either
is unreachable. A failed health check therefore identifies a dependency
problem, not necessarily a crashed API process. Monitor the API service and
its logs as well. `/health` does not verify that artifact storage is writable,
that backups completed, or that a restore will work; those need separate
checks.

The backend emits request logs to standard output for the hosting provider to
collect. Configure log retention and alerts in the provider's logging or
monitoring service. Ganji does not currently configure an external error
tracker, metrics dashboard, or backup monitor automatically.

## Before launch checklist

- [ ] Choose local persistent storage for one API instance, or implement an
      object-storage adapter before using multiple instances.
- [ ] Set `STORAGE_PATH` to the mounted persistent directory (local disk only).
- [ ] Upload, download, restart/redeploy, and download a test artifact again.
- [ ] Enable PostgreSQL backups and off-host artifact backups.
- [ ] Securely back up `PREIMAGE_ENCRYPTION_KEY` and other production secrets.
- [ ] Configure alerts for API/dependency errors, disk capacity, and failed
      backups.
- [ ] Complete a database-plus-artifacts restore rehearsal.

For the local storage environment variable, see
[Environment Variables](./ENVIRONMENT.md#backend-optionaltuning). For service
configuration and deal-flow testing, see the
[Full Cycle Testing runbook](./FULL_CYCLE_TESTING.md).
