## Context

The Linux test helper reads `/proc/<pid>/stat` to match both PID and start time. It already treats a missing file and a zombie or dead process as absent. Linux can also return `ESRCH` after opening the file if the process has since been reaped.

## Goals / Non-Goals

Recognize both timings of process exit in the shared Linux test observer. Leave process identity checks, cleanup deadlines, signal handling and macOS tests unchanged.

## Decisions

Use `errors.Is` on the status read error to recognize `unix.ESRCH` through the file error wrapper. Return the existing zero process identity. Retrying could observe a different process and would add time to a bounded wait.

## Risks / Trade-offs

- A broad error check could hide an unreadable status file. Check permission and I/O errors separately and preserve parse failures.
- The race is intermittent. Hold a status descriptor across child reaping for a controlled check and repeat the existing handoff test under normal scheduling.
