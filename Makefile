BINARY ?= ssh-sandbox
GOOS ?= $(shell go env GOOS)
GOARCH ?= $(shell go env GOARCH)

GUEST_BINARY ?= internal/microvm/assets/guest-bootstrap

.PHONY: build guest-bootstrap test-vm test-packages release-check
ifeq ($(GOOS),darwin)
HOST_ENV = CGO_ENABLED=1 SDKROOT="$$(xcrun --sdk macosx --show-sdk-path)"
else
HOST_ENV = CGO_ENABLED=0
endif

ifneq ($(filter $(GOOS),darwin linux),)
build:
	@set -eu; stage=$$(mktemp -d .guest-build.XXXXXXXX); \
	trap 'rm -rf "$$stage"' 0; trap 'exit 1' HUP INT TERM; \
	$(MAKE) guest-bootstrap GUEST_BINARY="$$stage/guest-bootstrap"; \
	printf '{"Replace":{"internal/microvm/assets/bootstrap":"%s/guest-bootstrap"}}\n' "$$stage" > "$$stage/overlay.json"; \
	$(HOST_ENV) GOOS="$(GOOS)" GOARCH="$(GOARCH)" go build -overlay "$$stage/overlay.json" -o "$(BINARY)" .
ifeq ($(GOOS),darwin)
	codesign --force --sign - --entitlements virtualization.entitlements "$(BINARY)"
endif
else
build:
	go build -o "$(BINARY)" .
endif

guest-bootstrap:
	GOOS=linux GOARCH="$(GOARCH)" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$(GUEST_BINARY)" ./internal/guestbootstrap

test-packages:
	python3 -B scripts/test-packages.py

test-vm:
	@test "$(GOOS)" = darwin || test "$(GOOS)" = linux || { echo 'test-vm requires a supported macOS or Linux host' >&2; exit 1; }
	@test -n "$(VM_KERNEL)" && test -n "$(VM_IMAGE)" || { echo 'set VM_KERNEL to a compatible guest kernel and VM_IMAGE to an Alpine image matching the host architecture' >&2; exit 1; }
	$(MAKE) build
	$(call run_vm_tests)

define run_vm_tests
	@binary="$(BINARY)"; kernel="$(VM_KERNEL)"; \
	case "$$binary" in /*) ;; *) binary="$$PWD/$$binary";; esac; \
	case "$$kernel" in /*) ;; *) kernel="$$PWD/$$kernel";; esac; \
	$(HOST_ENV) SSHVM_TEST_BINARY="$$binary" SSHVM_TEST_KERNEL="$$kernel" SSHVM_TEST_IMAGE="$(VM_IMAGE)" python3 -B scripts/test-vm.py $(1)
endef

release-check:
	@test "$(GOOS)/$(GOARCH)" = "$$(go env GOHOSTOS)/$$(go env GOHOSTARCH)" || { echo 'release-check requires a native build'; exit 1; }
	@set -eu; stage=$$(mktemp -d "$${TMPDIR:-/tmp}/sshvm-release.XXXXXXXX"); \
	trap 'rm -rf "$$stage"' 0; trap 'exit 1' HUP INT TERM; \
	python3 -B scripts/vm_inputs.py "$$stage"; \
	$(MAKE) test-vm VM_KERNEL="$$stage/kernel"

verify-access:
	@python3 -B scripts/verify_access.py

.PHONY: test-access verify-access check-access-reports
check-access-reports:
	@python3 -B scripts/access_report.py

test-access:
	@test -S "$(ACCESS_SOCKET)" && test -f "$(ACCESS_CA)" && test -f "$(ACCESS_TOKEN)" && test -n "$(ACCESS_FGA)" && test -f "$(VM_KERNEL)" && test -n "$(VM_IMAGE)" || { echo 'incomplete access fixtures'; exit 1; }
	$(call run_vm_tests,--access --build)
