#!/usr/bin/env python3
"""Rename this template's module and Go imports before starting a new project."""
import pathlib
import re
import sys

root = pathlib.Path(__file__).resolve().parents[1]
if len(sys.argv) != 2 or not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._~/-]+", sys.argv[1]) or '..' in sys.argv[1]:
    raise SystemExit('Usage: python3 scripts/rename_module.py github.com/your-org/your-project')
module_file = root / 'go.mod'
old = re.search(r'^module (\S+)', module_file.read_text(), re.M).group(1)
new = sys.argv[1]
for path in [module_file, root / 'AGENTS.md', *root.rglob('*.go')]:
    content = path.read_text()
    path.write_text(content.replace(old, new))
print(f'Module renamed: {old} -> {new}')
print('Next: go mod tidy, task sqlc, task swagger, go test ./...')
