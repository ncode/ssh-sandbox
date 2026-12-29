## 1. Reproduce and bound the failure

- [x] 1.1 Reproduce the file lookup failure during simultaneous signed guest starts, verify that the affected worker still holds its input and compare with the preceding package.
- [x] 1.2 Add deterministic tests for both boot loader inputs and the read-only disk, immediate success, a repeated error, a closed file, other paths and operations, and cancellation.

## 2. Recover the affected operation

- [x] 2.1 Retry only the failed macOS constructor once for a matching file that remains open. Keep the same inputs and context and propagate the final result.
- [x] 2.2 Verify the original startup scenarios and repeat simultaneous guest starts with the signed package. Keep the existing guest assertions and record the results.

## 3. Verify and review

- [x] 3.1 Run focused tests, the race suite, vet, strict OpenSpec validation and native release checks. Verify the paired broker matrix on both backends.
- [x] 3.2 Review the exact implementation, correct any confirmed findings and recheck affected behavior.
