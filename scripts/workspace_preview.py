#!/usr/bin/env python3
"""Build a local preview from explicitly approved project files, never credentials."""
from pathlib import Path
import json
import os

paths = [
    "deploy/target.example.yaml",
    "deploy/ansible/docker-runner.yaml",
    "deploy/checks/docker-readiness.sh",
]
root = Path(__file__).resolve().parent.parent
files = []
for name in paths:
    path = root / name
    if path.is_symlink() or path.resolve() != path or not path.is_file():
        raise SystemExit(f"Not an ordinary project file: {name}")
    blob = path.read_bytes()
    if len(blob) > 150_000 or b"-----BEGIN " + b"OPENSSH PRIVATE KEY-----" in blob or b"-----BEGIN " + b"PRIVATE KEY-----" in blob:
        raise SystemExit(f"Refusing oversized or private material: {name}")
    files.append({"path": name, "content": blob.decode("utf8")})
data = json.dumps(files, ensure_ascii=False).encode()
if len(data) > 500_000:
    raise SystemExit("Workspace preview exceeds its size limit")
out = root / ".drydock"
out.mkdir(mode=0o700, exist_ok=True)
if out.is_symlink() or out.resolve() != out:
    raise SystemExit("Workspace storage must be an ordinary local directory")
temp = out / f".workspace-preview-{os.getpid()}"
fd = os.open(temp, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
with os.fdopen(fd, "wb") as stream:
    stream.write(data)
os.replace(temp, out / "workspace-preview.json")
print(f"Prepared {len(files)} explicitly listed source files.")
