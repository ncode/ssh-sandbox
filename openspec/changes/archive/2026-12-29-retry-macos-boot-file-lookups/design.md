## Context

The macOS worker receives open files for its kernel, initial RAM disk and root archive. Its native boot loader and disk attachment constructors check the corresponding descriptor paths. In repeated two-guest starts, a failed path lookup could be followed immediately by successful metadata reads through both the held file and its descriptor path. This observation covers all three inputs. The underlying operating system cause remains unknown.

## Goals / Non-Goals

**Goals**

- Recover a transient lookup with the same held file before the worker creates a VM.
- Give permanent errors and cancellation a deterministic exit path.

**Non-Goals**

- Restart a worker, reopen configured filenames, serialize independent guests or relax the guest tests.
- Change the Linux worker, disk creation, guest admission, boot deadlines or public configuration.

## Decisions

- Wrap only the boot loader and read-only disk constructors. Repeating the entire configuration could repeat disk creation or other side effects. Keep writable disk handling and VM creation outside the wrapper.
- Inspect wrapped path errors for a metadata lookup, the bad descriptor error and the exact descriptor path of one of that operation's inputs. Confirm the held file still answers a direct metadata request. Reopening its configured pathname could select a different generation.
- Retry each affected constructor immediately at most once while the original context is live. Kernel and initial RAM disk share the boot loader attempt. The read-only disk has a separate attempt. Propagate the second result directly. Additional backoff would consume boot time without evidence of a benefit.
- Exercise the wrapper with real temporary files and a deterministic failing constructor. Keep the existing guest assertions and repeat simultaneous starts with the native signed package.

## Risks / Trade-offs

- A real close could also report a bad descriptor. Limit the retry to an input that still passes the direct file check.
- A repeat lookup can fail again. Keep the error visible and retain the existing worker teardown.
- A finite hardware run cannot prove recurrence impossible. Report the repetition count and keep deterministic coverage for the failure branches.
