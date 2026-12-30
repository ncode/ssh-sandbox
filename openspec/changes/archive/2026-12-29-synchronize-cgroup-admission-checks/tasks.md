## 1. Reproduce the race

- [x] 1.1 Reproduce the failure in the live test and verify how delayed slot release affects the next connection.

## 2. Isolate rejection and recovery

- [x] 2.1 Separate the prepared rejection cases, require fresh state and retain the memory, mount and launch checks.
- [x] 2.2 Verify a real rejection and use bounded replacement dialing for recovery on the same single-slot service.

## 3. Verify the test

- [x] 3.1 Run the live checks with and without mount coverage, repeat with delayed slot release and confirm unexpected outcomes still fail.
- [x] 3.2 Run Go vet, race tests and strict OpenSpec validation and review the final diff.
