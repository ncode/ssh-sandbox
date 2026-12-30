## 1. Reproduce the failure

- [x] 1.1 Trace the handoff wait and reproduce the Linux status read after child reaping.

## 2. Handle process exit

- [x] 2.1 Treat a wrapped ESRCH from the Linux test status read as process exit.
- [x] 2.2 Verify that other read and parse errors still fail and live process identities still match.

## 3. Verify the change

- [x] 3.1 Repeat the exit-before-acknowledgment case on Linux and run the complete worker handoff test.
- [x] 3.2 Run the package tests, race detector and static checks.
