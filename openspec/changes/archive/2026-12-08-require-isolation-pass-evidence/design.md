## Context

A successful parent test can hide a filtered or skipped isolation subtest. A release must demonstrate that separate SSH connections actually get separate writable roots.

## Decisions

Extend the runner’s explicit pass set with the exact two existing writable-root-isolation child names. Continue checking package identity, process status and the existing four passes. Use synthetic Go test events in the packaging test for missing and skipped children and keep the live isolation checks as the source of real pass events.

## Verification

- **Parent passes without isolation.** When either mode passes but its isolation child was omitted or skipped, the runner fails and reports the missing qualified test name.
- **Both children pass.** When all mandatory cases pass in the selected package and the process succeeds, the runner succeeds.
- **Wrong source or failed process.** When a required pass exists only in another package or the test process fails, the runner fails.
