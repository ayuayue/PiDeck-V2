#!/usr/bin/env python3
"""Regenerate Pinica icons from assets/pinica.svg (no Pillow required).

Preferred entry point: go run ./scripts/iconassets
"""
import subprocess
from pathlib import Path

if __name__ == "__main__":
    raise SystemExit(subprocess.call(
        ["go", "run", "./scripts/iconassets"],
        cwd=Path(__file__).resolve().parents[1],
    ))
