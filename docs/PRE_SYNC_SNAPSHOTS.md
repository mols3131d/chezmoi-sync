# Pre-sync snapshots and restore

[Issue #2](https://github.com/mols3131d/chezmoi-sync/issues/2) covers delegated file installation and pre-sync snapshots. See the [command reference](../skills/chezmoi-sync-help/SKILL.md#restore-the-full-local-inventory) for preview and confirmation steps.

**A selection limits writes. A snapshot covers the whole local inventory.** For example, syncing `cfg/a` must leave a conflict in `cfg/b` untouched. Restoring that snapshot later must show any edits to `cfg/b` that the user would lose.

## Which changes can sync automatically?

Compare the home file and rendered source with the last verified home version in chezmoi's `entryState`. Keep the current checks for new files, missing or unreliable baselines, conflicting edits, permissions and active configuration.

| Change                                                          | Action                                                                                                                 |
| --------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| Ordinary source edit or new file with a clear destination       | Deploy the scanned bytes to the planned home path.                                                                     |
| Ordinary home edit                                              | Capture the scanned bytes at the original source path with the original permissions restricted by the effective umask. |
| Template output changed, home still matches its baseline        | Deploy the checked rendering. Keep the template intact.                                                                |
| Home edit of a rendered template                                | Report `review`. Preserve both files and the baseline.                                                                 |
| Ambiguous change or a write that cannot be confined to the plan | Report the path and reason before writing.                                                                             |

Home edits of rendered templates require review. [chezmoi v2.75.0 skips templates during re-add](https://github.com/twpayne/chezmoi/blob/v2.75.0/internal/cmd/readdcmd.go#L93-L107), even when it exits successfully. The original template and its baseline stay intact.

## How to limit a write to the checked file

Keep the three-way planner, the external checks and the Betterleaks scans under both real path names. Acquire the exclusive `.chezmoi-sync/lock` before planning a write and pass it to writing children. Refuse automatic writes while a legacy recovery record, an unfinished sync or a restore is outstanding.

The writer uses private temporary files and chezmoi for installation. On Linux, it takes a read lease where supported. Only a request with `--apply`, at least one change and a successful preflight can create a snapshot. A sync preview or no-op leaves managed files and snapshots unchanged. A forced termination can leave private working copies in the system temporary directory.

```mermaid
flowchart TD
    Plan["Plan and scan the selection"] --> Gate{"Ready to write?"}
    Gate -->|No| Report["Report without writing"]
    Gate -->|Yes| Snap{"Full snapshot committed?"}
    Snap -->|No| Stop["Stop before the first write"]
    Snap -->|Yes| Prepare["Prepare one file in isolation"]
    Prepare --> Check{"Bytes, mapping and mode valid?"}
    Check -->|No| Hold["Keep recovery data and stop"]
    Check -->|Yes| Write["Apply checked bytes and verify"]
    Write -->|Failure| Hold
    Write -->|More paths| Prepare
    Write -->|Last path| Final["Recheck the batch before rotation"]
```

### Prepare a single candidate

- **Source to home.** Save the exact bytes checked by Betterleaks. A template can inspect the command and arguments, so `cat`, `dump` and a dry run can all agree while a live `apply` produces different bytes. Never ask the live writer to render the original template again. A failed `verify` would detect the change after installation.
- **Home to source.** Run `re-add --recursive=false` with private copies of the selected home input and source file, isolated configuration and a separate state database. Exclude siblings and directory rules. [An exact ancestor can trigger sibling processing](https://github.com/twpayne/chezmoi/blob/v2.75.0/internal/cmd/readdcmd.go#L216-L348) even with an explicit target. Never run `re-add` against the live checkout under an `exact_` directory.

Require a single regular output matching the scanned digest. For an `empty_` source, chezmoi 2.75 can discard a whitespace-only edit. In that case use the scanned literal bytes and verify the resulting file. Discard the private result on any discrepancy. A name chosen by `re-add` belongs only to its temporary directory. For example, under umask 0077 it can replace `foo` with `private_foo`. Publishing both names would make the next `managed` lookup ambiguous. Likewise, a temporary mode of 0644 cannot authorize widening a 0600 source.

### Publish and verify

On Windows, chezmoi writes existing files in place. The open handle that protects the original from concurrent writes would block that operation. Instead, run `apply` against a private copy with the planned original digest. Check its output against the scanned digest, recheck the live plan and file identity, then replace the name through the verified parent handle while the original remains guarded. A second hard link to the old file keeps its original contents.

1. Build a private, one-file chezmoi source containing the checked bytes as a literal file. Pin the temporary source, working tree, configuration and state database explicitly. Disable hooks and Git automation. Set the destination to the verified parent of the original write path, except for Windows replacements. Check the resulting target name, type, bytes and mode with `dump`. If the exact result cannot be represented, stop before publication.
2. Seed a separate working `entryState` for the target with the planned pre-write state or absence. For a capture this describes the old **source** file. Keep the real sync baseline keyed by the **home** path. Recheck the live roots, configuration, mapping, original baseline, both file digests, modes and parent identities immediately before writing.
3. Use `apply --error-on-conflict --recursive=false --include=files` for the one target. Create only planned missing parents and record their baselines separately. Omit `--parent-dirs` on live writes because it can widen an existing parent from 0700 to 0755. Preserve the existing ownership and metadata checks. Refuse any case where those checks cannot be enforced.
4. Check installed bytes, mode and mapping, then record and read back the real home baseline. Recheck the original rendering and status. If a capture installed different bytes, restore the original source and baseline immediately from the snapshot when the path still identifies that write. Preserve evidence and block further writes if rollback is unsafe or fails.
5. Repeat verification for earlier paths after later writes, including on partial failure. Remove private working copies after verification. The lock serializes cooperating writers only. Separate editors can still save after a check, and a batch has no multi-file atomicity guarantee.

## What a snapshot contains

For `sync --apply` with changes, commit a self-contained `.chezmoi-sync/snapshots/<id>/` before the first live mutation, including parent creation. Keep this directory outside managed paths and Git. Use private directories (0700) and files (0600), or a private inherited Windows ACL. On Windows, use a home and temporary directory accessible only to the intended account. Home files can contain plaintext even when their sources are encrypted.

- Build the **full** local inventory even for a single selection. Check for incomplete `managed` results independently of the selected paths. On any inventory or capture failure, report the path and reason and retain all previous snapshots.
- Record both roots and the `in_progress` state in `manifest.json`. For each entry record its mapping, presence, type, permissions, missing parents and original file and parent baselines, including absence. Store raw source and home contents or link targets separately in `blobs/<sha256>`. Capture local conflicts, templates, `encrypted_`, `symlink_`, `create_` and `modify_` entries without decrypting or executing them.
- Block archive and templated external manifests before discovery. Exclude safe external files, Git repositories and `external_` trees. Leave Git history and unmanaged paths alone.
- Record verified post-sync digests for both sides, including unselected entries, to identify later edits. Mark the snapshot complete only after final verification. Previews, no-ops and failed captures consume no slots.

## Snapshot retention

By default, each destination keeps the **three newest completed write snapshots**. To keep more or fewer, put a single decimal integer (for example, `10`) in `.chezmoi-sync/snapshot-retention` under the destination root. Use a regular file of at most 64 bytes, with a value from 1 to 2147483647. Surrounding whitespace is allowed. Remove the file to return to three. An unreadable or invalid setting stops the command before managed writes or pruning. Correct the setting before retrying.

The limit is read when the snapshot journal opens. After pulling changes, `update` runs `status` and reads the limit again. Lowering it immediately hides older completed snapshots from the list and from restore by position or ID, even after a preview. Raising it again before the next completed write makes them available again. Only completion of a new write snapshot, including completion through recovery, removes excess history. Listing, preview, restore, no-op syncs and failed captures never rotate history.

An `in_progress` snapshot and the `active` restore bundle do not count toward the limit and are never pruned. If a lower limit hides the original target of an interrupted restore, raise the limit to retry that target or rewind with `active`.

## Restore and interruption

Resolve the listed positions, starting at 1 for the newest completed snapshot, to a stable snapshot ID. Preview the complete set of creates, replacements, removals and baseline changes. Highlight edits since the recorded post-sync state. Bind confirmation to the ID and the live state seen in the preview. A later sync can change what position 1 means.

Before writing, validate all blobs, roots, mappings, parent paths, permissions and baselines under the lock. Stop if the snapshot changed or disappeared, any live input drifted, or a restore would touch an external or newly managed path. Consent to discard a displayed edit never covers a later edit.

A missing source file can be recreated only when its parent still exists and the original target mapping can be verified. Dynamic ignore rules, removal rules, a renamed source or an overlapping checkout can prevent this check. Resolve these cases manually before previewing again. Existing parent directory permissions are preserved. A missing home parent is recreated with its saved permissions only when those permissions allow the planned writes.

Save the pre-restore state in a private `.chezmoi-sync/active/` bundle. Restore the selected snapshot directly. Remove entries explicitly recorded as absent and remove only empty parents created by sync. Preserve paths outside the inventory. Use `state set` for saved baselines and `state delete` for absent ones. Verify both trees and the baselines before clearing the bundle.

```mermaid
stateDiagram-v2
    state "Check recovery records" as Check
    state "Sync in progress" as Sync
    state "Restore active" as Restore
    state "Writes blocked" as Blocked
    state "Rotate snapshots" as Rotate
    state "Clear active bundle" as Clear
    [*] --> Check
    Check --> Sync : Snapshot saved
    Check --> Blocked : Unresolved
    Check --> Restore : Bundle saved
    Sync --> Rotate : Verified
    Sync --> Blocked : Failed
    Restore --> Blocked : Failed
    Restore --> Clear : Verified
    Rotate --> [*]
    Clear --> [*]
    Blocked --> [*] : Recovery verified
```

Keep the `in_progress` snapshot or active bundle intact after interruption. An explicit recovery must verify the resolution before automatic writes resume. Use `recover` to confirm an interrupted file or `restore` with the matching interrupted snapshot ID to rewind a batch. Older recovery records have no matching snapshot and must be resolved with `recover`. A restore preview records a single confirmation under the same lock. A subsequent preview replaces it. The `--force` flag only permits losing the edits in that preview.

## How to verify the implementation

The existing CLI must keep passing [the selection and template tests](../tests/e2e/contracts_test.go) and [the Linux source name and permission tests](../tests/e2e/sandbox_unix_test.go). The [snapshot](../tests/e2e/snapshot_test.go) and [restore](../tests/e2e/restore_test.go) tests use isolated homes.

For restore, test both rows with otherwise identical inputs. Restoring only the files leaves a baseline of B and reverses the next sync.

| Pre-sync and restored home | Raw source | Restored baseline | Next action |
| -------------------------- | ---------- | ----------------- | ----------- |
| A                          | B          | A                 | `apply`     |
| B                          | A          | A                 | `re-add`    |

Also exercise the [remaining acceptance criteria](https://github.com/mols3131d/chezmoi-sync/issues/2#acceptance-criteria) on Linux, Windows and a filesystem without read leases. Include an unselected edit, a fourth successful sync, a failed capture, rotation between preview and confirmation, and termination during each kind of write.
