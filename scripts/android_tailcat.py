"""Pinned Android Tailcat acquisition and validation for the local APK builder."""
from __future__ import annotations

import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import struct
import sys
import tarfile

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "runtime/android"))
from bundle.sources import Downloader

VERSION = "0.8.0"
ARCHIVE_NAME = f"tailcat_{VERSION}_android_arm64.tar.gz"
URL = f"https://github.com/tailscale/tailcat/releases/download/v{VERSION}/{ARCHIVE_NAME}"
ARCHIVE_SIZE = 7258802
ARCHIVE_SHA256 = "b89eaad9bf187c1e7b11617c274e7fc7c70050f186ee12f9631e379ceba1bbf1"
EXECUTABLE_SHA256 = "271f2c42531cfcaf7456b6faddf20a3c0a932b01d6abf08506962aeeb065f77a"
MAX_TAR_SIZE = 32 * 1024 * 1024
ASSET_LIMITS = {
    "tailcat": 24 * 1024 * 1024,
    "tailcat.json": 1024,
    "tailcat-LICENSE": 16 * 1024,
    "tailcat-THIRD_PARTY_NOTICES.md": 256 * 1024,
}
ASSET_NAMES = tuple(ASSET_LIMITS)


def notice_assets():
    # Keep APK notices identical across Git LF and Windows CRLF checkouts.
    directory = ROOT / "android/runtime"
    return {
        "tailcat-LICENSE": (directory / "TAILCAT_LICENSE.txt").read_text(encoding="utf-8").encode("utf-8"),
        "tailcat-THIRD_PARTY_NOTICES.md": (directory / "TAILCAT_THIRD_PARTY_NOTICES.md").read_text(encoding="utf-8").encode("utf-8"),
    }


def validate_elf(data):
    """Require an ELF64 AArch64 PIE loaded by Android's own linker."""
    if not 64 <= len(data) <= ASSET_LIMITS["tailcat"] or data[:7] != b"\x7fELF\x02\x01\x01":
        raise ValueError("Tailcat must be a bounded ELF64 little-endian executable")
    kind, machine, version, entry, phoff, _, _, ehsize, phsize, phnum, _, _, _ = struct.unpack_from(
        "<HHIQQQIHHHHHH", data, 16)
    if (kind != 3 or machine != 183 or version != 1 or ehsize != 64 or
            phsize != 56 or not 1 <= phnum <= 128 or phoff < 64 or phoff + phnum * phsize > len(data)):
        raise ValueError("Tailcat must be an AArch64 ELF PIE with valid program headers")
    interpreters, dynamics, entry_loaded, pie = 0, 0, False, False
    for index in range(phnum):
        ptype, flags, offset, address, _, size, memory, _ = struct.unpack_from(
            "<IIQQQQQQ", data, phoff + index * phsize)
        if offset > len(data) or size > len(data) - offset:
            raise ValueError("Tailcat ELF segment extends past the executable")
        if ptype == 1:
            if memory < size:
                raise ValueError("Tailcat ELF load segment is malformed")
            entry_loaded |= bool(flags & 1 and address <= entry < address + size)
        elif ptype == 3:
            interpreters += 1
            if data[offset:offset + size] != b"/system/bin/linker64\0":
                raise ValueError("Tailcat ELF must use the Android linker64 interpreter")
        elif ptype == 2:
            dynamics += 1
            if not size or size % 16 or size > 65536:
                raise ValueError("Tailcat ELF dynamic table is malformed")
            terminated = False
            for position in range(offset, offset + size, 16):
                tag, value = struct.unpack_from("<qQ", data, position)
                if tag == 0:
                    terminated = True
                    break
                if tag == 0x6FFFFFFB and value & 0x08000000:
                    pie = True
            if not terminated:
                raise ValueError("Tailcat ELF dynamic table is unterminated")
    if interpreters != 1 or dynamics != 1 or not entry_loaded or not pie:
        raise ValueError("Tailcat must be an Android PIE with DF_1_PIE and a loaded entry point")


def unpack_archive(path):
    """Read only the three release files; never extract archive paths to disk."""
    path = Path(path)
    if path.is_symlink() or not path.is_file() or path.stat().st_size != ARCHIVE_SIZE:
        raise ValueError("Tailcat archive size or file type differs from its pinned input")
    with path.open("rb") as source:
        compressed = source.read(ARCHIVE_SIZE + 1)
    if len(compressed) != ARCHIVE_SIZE or hashlib.sha256(compressed).hexdigest() != ARCHIVE_SHA256:
        raise ValueError("Tailcat archive SHA-256 differs from its pinned input")
    try:
        with gzip.GzipFile(fileobj=io.BytesIO(compressed)) as stream:
            data = stream.read(MAX_TAR_SIZE + 1)
        if len(data) > MAX_TAR_SIZE:
            raise ValueError("Tailcat archive expanded size limit exceeded")
        limits = {"tailcat": ASSET_LIMITS["tailcat"], "LICENSE": ASSET_LIMITS["tailcat-LICENSE"],
                  "README.md": 256 * 1024}
        files = {}
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:") as archive:
            for member in archive:
                if (member.name not in limits or member.name in files or not member.isfile() or
                        member.linkname or member.issparse() or member.pax_headers):
                    raise ValueError(f"unsafe or duplicate Tailcat archive entry: {member.name!r}")
                if not 0 < member.size <= limits[member.name]:
                    raise ValueError(f"Tailcat archive entry size limit exceeded: {member.name}")
                with archive.extractfile(member) as source:
                    files[member.name] = source.read(member.size + 1)
                if len(files[member.name]) != member.size:
                    raise ValueError(f"truncated Tailcat archive entry: {member.name}")
        if files.keys() != limits.keys():
            raise ValueError("Tailcat archive is missing a required release file")
    except (OSError, EOFError, tarfile.TarError) as error:
        raise ValueError(f"invalid Tailcat archive: {error}") from error
    validate_elf(files["tailcat"])
    return files


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate Tailcat metadata field: {key}")
        result[key] = value
    return result


def validate_assets(assets):
    if assets.keys() != ASSET_LIMITS.keys():
        raise ValueError("Tailcat assets are missing or unexpected")
    for name, limit in ASSET_LIMITS.items():
        if not isinstance(assets[name], bytes) or not 0 < len(assets[name]) <= limit:
            raise ValueError(f"Tailcat asset size or type is invalid: {name}")
    try:
        manifest = json.loads(assets["tailcat.json"].decode("utf-8"), object_pairs_hook=unique_object)
    except (UnicodeError, ValueError) as error:
        raise ValueError(f"invalid Tailcat metadata: {error}") from error
    if (not isinstance(manifest, dict) or manifest.keys() != {"version", "sha256"} or
            manifest["version"] != VERSION or not isinstance(manifest["sha256"], str) or
            not re.fullmatch(r"[0-9a-f]{64}", manifest["sha256"])):
        raise ValueError("Tailcat metadata must contain the pinned version and executable SHA-256")
    validate_elf(assets["tailcat"])
    digest = hashlib.sha256(assets["tailcat"]).hexdigest()
    if digest != manifest["sha256"] or digest != EXECUTABLE_SHA256:
        raise ValueError("Tailcat executable SHA-256 differs from its metadata or pinned release")
    for name, expected in notice_assets().items():
        if assets[name] != expected:
            raise ValueError(f"Tailcat license or third-party notices differ from their input: {name}")


def prepare_assets(cache, proxy=None):
    downloader = Downloader(cache, proxy=proxy)
    path, _ = downloader.get(URL, ARCHIVE_NAME, expected=ARCHIVE_SHA256,
                             size=ARCHIVE_SIZE, cap=ARCHIVE_SIZE, role="android-tailcat")
    files = unpack_archive(path)
    assets = notice_assets()
    if files["LICENSE"] != assets["tailcat-LICENSE"]:
        raise ValueError("Tailcat archive license differs from the recorded upstream license")
    assets.update({"tailcat": files["tailcat"], "tailcat.json": json.dumps({
        "version": VERSION, "sha256": hashlib.sha256(files["tailcat"]).hexdigest(),
    }, sort_keys=True).encode("utf-8")})
    validate_assets(assets)
    return assets
