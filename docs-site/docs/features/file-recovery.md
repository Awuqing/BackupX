---
title: File recovery
description: Find a deleted file across backups, compare two recovery points and restore selected paths to a new directory.
---

Suppose a deployment removed `website/config/routes.json`. Find the last backup containing that file, recover it to a separate directory, then review the configuration before replacing the live copy.

## Find the right version

1. Open **File recovery** and choose the file task. The **File recovery** link in a backup record opens that version directly. In **Browse files**, clear any selection to see **Browse full catalog and history**.
2. Choose **Search versions** and enter `routes.json` or part of its path. Each batch checks eight successful backups and previews up to three matches per backup. Choose **Load older backups** to continue.
3. Check the timestamp (UTC), execution node, source directory and full path. If the task changed sources, two unrelated files can have the same name. Open a match to locate the exact entry in that backup.
4. If the file is already visible, choose **History** on its row to look up that exact path. Matching preserves case and leading or trailing spaces.

No matches means the catalog was checked. An unavailable catalog leaves the answer unknown. For example, an older differential may lack its change list or full baseline. Exact history separates records whose source differs or cannot be confirmed. Open those recovery points individually to investigate.

## Compare two recovery points

Choose a comparison backup from the same task, execution node and recorded source paths. Changes run from the comparison backup to the currently open one. With today's backup open and yesterday's as the comparison, a file found only in #42 can be recovered by choosing **View #42**. Switching tasks or recovery points clears the selection after confirmation.

- Browsing lists direct children. Search, type filters and comparisons include descendants. Go back to **All files** to widen the scope.
- Comparison uses path, type, size, modification time, permissions and recorded link targets. For directories it checks type and permissions. Renames appear as a missing path and an added path.
- Matching metadata cannot prove identical file contents. The catalog has no per-file content digest. Directory sizes sum logical file sizes. Download and scratch space requirements can be much larger.

## Restore to a new directory

1. Select entries across folders and pages. Selecting a directory includes all descendants, even those hidden by filters. Open the selection count to review the complete list and remove unwanted paths.
2. Choose **Restore selection**. Leave **Require a new directory** enabled and enter a writable absolute path on the Master such as `/srv/recovery/review-42`. In Docker, mount persistent storage with write access and enter its path inside the container.
3. Check the destination preview. The example lands at `/srv/recovery/review-42/website/config/routes.json`. The final directory must be unused. Even an empty directory, or one created while the job waits, stops the restore.
4. Follow the restore record, then inspect the recovered contents, permissions and application behavior. Restoring a symbolic link alone leaves its target out. Select the target separately if needed.

:::warning
**Task default** uses the parent of the task's first source path as the extraction root. With `/srv/website` as the source, the root is `/srv`. Restoring `website/config/routes.json` there can overwrite the live file at `/srv/website/config/routes.json`. Check the root and the first item's full path every time, especially if you opened the restore dialog from **Backup Records**.

For a drill, choose **Another directory** outside all source trees and enable **Require a new directory**. Merging into an existing directory can replace files and apply deletions recorded in a differential. If a job fails, files already restored can remain. Inspect the destination and use a new name for a retry.
:::

## Scope and preparation

- Viewers can browse and compare. Operators and administrators can restore selected paths from file backups made on the Master. Historical Agent backups stay with the original node.
- Browsing reads metadata only. Archive restores download, verify and unpack the artifacts. Allow temporary space for the full chain, including the matching baseline for a differential. CDC snapshots need the repository index and referenced chunks. A visible catalog alone cannot establish that those objects are readable.
- New tar archives preserve relative links within the archive. Directory backups skip external links and special files with a log entry. Missing link targets in old archive headers cannot be reconstructed. Give multiple sources distinct top-level names to avoid conflicting archive paths.
- On Unix, `data\draft` and `data/draft` are different paths. Use a full or differential tar backup to preserve literal backslashes in filenames. CDC reports the incompatible name and stops before processing that entry.
- Schedule [deep verification](./backup-types#verification-and-recovery-drills) and rehearse restores. Save the data directory, configuration and encryption keys before an [upgrade](../operations/upgrade-recovery).
