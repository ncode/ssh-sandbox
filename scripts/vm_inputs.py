"""Stage the same pinned inputs for a native release or access check."""
import hashlib
import os
import re
import shutil
import sys
from pathlib import Path


def digest(path):
    checksum = hashlib.sha256()
    with path.open("rb") as source:
        for part in iter(lambda: source.read(1024 * 1024), b""):
            checksum.update(part)
    return checksum.hexdigest()


def stage_kernel(stage):
    image = re.fullmatch(r"[^\s@]+@sha256:([a-f0-9]{64})", os.environ.get("VM_IMAGE", ""))
    if not image:
        raise ValueError("set VM_IMAGE to an image pinned by SHA-256 digest")
    source = Path(os.environ.get("VM_KERNEL", ""))
    kernel = stage / "kernel"
    if source.is_file():
        with source.open("rb") as src, kernel.open("xb") as dst:
            shutil.copyfileobj(src, dst)
        kernel.chmod(0o400)
        checksum = digest(kernel)
        if checksum == os.environ.get("VM_KERNEL_SHA256"):
            return checksum, image[1]
    raise ValueError("set VM_KERNEL and its matching VM_KERNEL_SHA256")


if __name__ == "__main__":
    try:
        stage_kernel(Path(sys.argv[1]))
    except ValueError as exc:
        sys.exit(str(exc))
    except OSError:
        sys.exit("failed to stage kernel")
