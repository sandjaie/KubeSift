#!/usr/bin/env python3
# Purpose: Collect redistribution notices for the shipped Go and frontend code.
# Used by: build/package-macos.sh after the production build.
# Responsibilities: Preserve license and attribution files in the signed application.
# Important: Missing module licenses stop packaging before signing.
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

destination = Path(sys.argv[1])
destination.mkdir(parents=True)
frontend = Path("internal/desktop/assets/dist/.vite/frontend-licenses.json")
entries = json.loads(frontend.read_text())
if not entries:
    sys.exit("Missing frontend dependency notices")


toolchain = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
for filename in ("LICENSE", "PATENTS"):
    shutil.copyfile(toolchain / filename, destination / ("Go-" + filename))

template = "{{if and .Module (not .Module.Main)}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}|{{.Dir}}{{end}}"
packages = set()
for target, environment in [
    ("./cmd/kubesift", {}),
    ("./cmd/helm-render-worker", {"GOOS": "wasip1", "GOARCH": "wasm", "CGO_ENABLED": "0"}),
]:
    output = subprocess.check_output(
        ["go", "list", "-deps", "-tags", "production", "-f", template, target],
        env={**os.environ, **environment}, text=True,
    )
    packages.update(filter(None, output.splitlines()))

checked = set()
for package in sorted(packages):
    module, version, root, directory = package.split("|")
    root = Path(root)
    directory = Path(directory)
    while directory not in checked:
        relative = directory.relative_to(root)
        notices = [p for p in directory.iterdir() if p.is_file() and p.suffix.lower() != ".go" and
                   p.name.upper().startswith(("LICENSE", "LICENCE", "COPYING", "NOTICE", "PATENTS"))]
        if directory == root and not notices:
            sys.exit(f"Missing distribution notices for {module} {version}")
        if notices:
            folder = destination / "go" / (module + "@" + version) / relative
            folder.mkdir(parents=True, exist_ok=True)
            for notice in notices:
                shutil.copyfile(notice, folder / notice.name)
        checked.add(directory)
        if directory == root:
            break
        directory = directory.parent

# The runtime npm package omits the upstream license file. Its matching Go
# module ships the same project's MIT copyright and permission notice.
for entry in entries:
    if entry.get("text"):
        continue
    if entry["name"] == "@wailsio/runtime" and entry.get("identifier") == "MIT":
        license_path = destination / "go/github.com/wailsapp/wails" / ("v3@v" + entry["version"]) / "LICENSE"
        entry["text"] = license_path.read_text()
    else:
        sys.exit(f"Missing frontend license text for {entry['name']}")
(destination / "frontend.json").write_text(json.dumps(entries, indent=2) + "\n")
