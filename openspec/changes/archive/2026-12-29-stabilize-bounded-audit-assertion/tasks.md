## 1. Reproduce the failure

- [x] 1.1 Run the writer between queue overflow and the assertion, then compare pending and cumulative drops.

## 2. Correct the assertion

- [x] 2.1 Check the lifetime total and repeat the failing schedule.
- [x] 2.2 Verify that absent overflow and a missing event count still fail independently.

## 3. Verify the change

- [x] 3.1 Repeat the test under varied scheduling on Linux and macOS.
- [x] 3.2 Run the full Go tests, race detector and static checks.
