"""Network-free regressions for pinned Android Tailcat inputs and APK assets."""
import gzip
import hashlib
import io
import json
from pathlib import Path
import struct
import tarfile
import tempfile
import unittest
from unittest import mock

import android_tailcat as tailcat


def android_elf():
    data = bytearray(512)
    data[:7] = b"\x7fELF\x02\x01\x01"
    struct.pack_into("<HHIQQQIHHHHHH", data, 16, 3, 183, 1, 0x10180, 64, 0, 0, 64, 56, 3, 0, 0, 0)
    struct.pack_into("<IIQQQQQQ", data, 64, 1, 5, 0, 0x10000, 0, len(data), len(data), 0x10000)
    interpreter = b"/system/bin/linker64\0"
    struct.pack_into("<IIQQQQQQ", data, 120, 3, 4, 256, 0x10100, 0, len(interpreter), len(interpreter), 1)
    struct.pack_into("<IIQQQQQQ", data, 176, 2, 6, 304, 0x10130, 0, 32, 32, 8)
    data[256:256 + len(interpreter)] = interpreter
    struct.pack_into("<qQqQ", data, 304, 0x6FFFFFFB, 0x08000000, 0, 0)
    return bytes(data)


def fixture_assets(binary=None):
    binary = android_elf() if binary is None else binary
    return tailcat.notice_assets() | {
        "tailcat": binary,
        "tailcat.json": json.dumps({"version": tailcat.VERSION,
                                    "sha256": hashlib.sha256(binary).hexdigest()}, sort_keys=True).encode(),
    }


def fixture_archive(entries=None):
    if entries is None:
        entries = [("tailcat", android_elf()), ("LICENSE", tailcat.notice_assets()["tailcat-LICENSE"]),
                   ("README.md", b"Synthetic release readme\n")]
    buffer = io.BytesIO()
    with tarfile.open(fileobj=buffer, mode="w", format=tarfile.PAX_FORMAT) as archive:
        for name, content in entries:
            member = name if isinstance(name, tarfile.TarInfo) else tarfile.TarInfo(name)
            if member.isfile():
                member.size = len(content)
            archive.addfile(member, io.BytesIO(content) if member.isfile() else None)
    return gzip.compress(buffer.getvalue(), mtime=0)


def archive_pin(data):
    return mock.patch.multiple(tailcat, ARCHIVE_SIZE=len(data), ARCHIVE_SHA256=hashlib.sha256(data).hexdigest())


class Response(io.BytesIO):
    status = 200

    def __init__(self, data):
        super().__init__(data)
        self.headers = {"Content-Length": str(len(data))}

    def geturl(self):
        return tailcat.URL


class TailcatTests(unittest.TestCase):
    def setUp(self):
        pin = mock.patch.object(tailcat, "EXECUTABLE_SHA256", hashlib.sha256(android_elf()).hexdigest())
        pin.start()
        self.addCleanup(pin.stop)
        network = mock.patch("urllib.request.OpenerDirector.open", side_effect=AssertionError("network forbidden in tests"))
        network.start()
        self.addCleanup(network.stop)

    def unpack(self, data):
        with tempfile.TemporaryDirectory() as temporary, archive_pin(data):
            path = Path(temporary) / tailcat.ARCHIVE_NAME
            path.write_bytes(data)
            return tailcat.unpack_archive(path)

    def test_release_source_is_fixed_and_https(self):
        self.assertEqual(tailcat.URL, "https://github.com/tailscale/tailcat/releases/download/v0.8.0/tailcat_0.8.0_android_arm64.tar.gz")
        self.assertEqual(tailcat.ARCHIVE_SIZE, 7258802)
        self.assertEqual(tailcat.ARCHIVE_SHA256, "b89eaad9bf187c1e7b11617c274e7fc7c70050f186ee12f9631e379ceba1bbf1")

    def test_notice_assets_are_stable_on_windows_crlf_checkouts(self):
        expected = tailcat.notice_assets()
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            directory = root / "android/runtime"
            directory.mkdir(parents=True)
            for source, asset in (("TAILCAT_LICENSE.txt", "tailcat-LICENSE"),
                                  ("TAILCAT_THIRD_PARTY_NOTICES.md", "tailcat-THIRD_PARTY_NOTICES.md")):
                (directory / source).write_bytes(expected[asset].replace(b"\n", b"\r\n"))
            with mock.patch.object(tailcat, "ROOT", root):
                self.assertEqual(tailcat.notice_assets(), expected)

    def test_regular_release_files_produce_raw_assets(self):
        files = self.unpack(fixture_archive())
        self.assertEqual(set(files), {"tailcat", "LICENSE", "README.md"})
        self.assertEqual(files["tailcat"], android_elf())
        tailcat.validate_assets(fixture_assets())

    def test_verified_cache_is_reused_and_tampering_is_redownloaded(self):
        data = fixture_archive()
        opener = mock.Mock()
        opener.open.side_effect = lambda *args, **kwargs: Response(data)
        with tempfile.TemporaryDirectory() as temporary, archive_pin(data), \
                mock.patch("bundle.sources.urllib.request.build_opener", return_value=opener):
            first = tailcat.prepare_assets(temporary)
            self.assertEqual(first, fixture_assets())
            self.assertEqual(tailcat.prepare_assets(temporary), first)
            self.assertEqual(opener.open.call_count, 1)
            cache = Path(temporary) / tailcat.ARCHIVE_NAME
            changed = bytearray(data)
            changed[-1] ^= 1
            cache.write_bytes(changed)
            self.assertEqual(tailcat.prepare_assets(temporary), first)
            self.assertEqual(opener.open.call_count, 2)
            self.assertEqual(cache.read_bytes(), data)
            self.assertEqual([path.name for path in Path(temporary).iterdir()], [tailcat.ARCHIVE_NAME])

    def test_download_rejects_wrong_hash_and_oversize_without_publishing_cache(self):
        data = fixture_archive()
        for downloaded, message in ((data[:-1] + bytes([data[-1] ^ 1]), "SHA-256"),
                                    (data + b"x", "size limit"), (data[:-1], "size mismatch")):
            opener = mock.Mock()
            opener.open.side_effect = lambda *args, payload=downloaded, **kwargs: Response(payload)
            with self.subTest(message=message), tempfile.TemporaryDirectory() as temporary, archive_pin(data), \
                    mock.patch("bundle.sources.urllib.request.build_opener", return_value=opener):
                with self.assertRaisesRegex(ValueError, message):
                    tailcat.prepare_assets(temporary)
                self.assertEqual(list(Path(temporary).iterdir()), [])

    def test_unpack_rechecks_the_archive_hash_and_size(self):
        data = fixture_archive()
        with tempfile.TemporaryDirectory() as temporary, archive_pin(data):
            path = Path(temporary) / "archive"
            path.write_bytes(data[:-1])
            with self.assertRaisesRegex(ValueError, "size"):
                tailcat.unpack_archive(path)
            path.write_bytes(data[:-1] + bytes([data[-1] ^ 1]))
            with self.assertRaisesRegex(ValueError, "SHA-256"):
                tailcat.unpack_archive(path)

    def test_archive_rejects_paths_links_duplicates_and_missing_files(self):
        normal = [("tailcat", android_elf()), ("LICENSE", b"license"), ("README.md", b"readme")]
        for name in ("../tailcat", "/tailcat", "dir/../../tailcat", "C:/tailcat", "dir\\tailcat", "extra"):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "unsafe"):
                self.unpack(fixture_archive(normal + [(name, b"x")]))
        for kind in (tarfile.SYMTYPE, tarfile.LNKTYPE, tarfile.DIRTYPE, tarfile.FIFOTYPE, tarfile.GNUTYPE_SPARSE):
            member = tarfile.TarInfo("tailcat")
            member.type, member.linkname = kind, "../outside"
            with self.subTest(kind=kind), self.assertRaisesRegex(ValueError, "unsafe"):
                self.unpack(fixture_archive([(member, b"")] + normal[1:]))
        with self.assertRaisesRegex(ValueError, "duplicate"):
            self.unpack(fixture_archive(normal + [normal[0]]))
        with self.assertRaisesRegex(ValueError, "missing"):
            self.unpack(fixture_archive(normal[:-1]))
        member = tarfile.TarInfo("tailcat")
        member.pax_headers = {"comment": "unexpected extension"}
        with self.assertRaisesRegex(ValueError, "unsafe"):
            self.unpack(fixture_archive([(member, android_elf())] + normal[1:]))

    def test_archive_expansion_and_individual_files_are_bounded(self):
        with mock.patch.object(tailcat, "MAX_TAR_SIZE", 1024):
            with self.assertRaisesRegex(ValueError, "expanded size limit"):
                self.unpack(fixture_archive())
        with self.assertRaisesRegex(ValueError, "entry size limit"):
            self.unpack(fixture_archive([("LICENSE", b"x" * (tailcat.ASSET_LIMITS["tailcat-LICENSE"] + 1))]))
        for invalid in (b"not gzip", gzip.compress(b"not a tar archive")):
            with self.subTest(invalid=invalid), self.assertRaisesRegex(ValueError, "invalid Tailcat archive"):
                self.unpack(invalid)

    def test_linux_nonpie_wrong_arch_and_malformed_elf_are_rejected(self):
        changes = [(0, b"not!"), (4, b"\x01"), (5, b"\x02"), (16, struct.pack("<H", 2)),
                   (18, struct.pack("<H", 62)), (32, struct.pack("<Q", 9999)),
                   (54, struct.pack("<H", 0)), (56, struct.pack("<H", 129)),
                   (128, struct.pack("<Q", 9999)), (256, b"/lib/ld-linux-aarch64"),
                   (312, struct.pack("<Q", 0)), (320, struct.pack("<q", 1)),
                   (24, struct.pack("<Q", 0xFFFFFF))]
        for offset, replacement in changes:
            data = bytearray(android_elf())
            data[offset:offset + len(replacement)] = replacement
            with self.subTest(offset=offset), self.assertRaisesRegex(ValueError, "ELF|PIE|linker"):
                tailcat.validate_elf(bytes(data))
        with self.assertRaises(ValueError):
            tailcat.validate_elf(android_elf()[:60])
        with self.assertRaisesRegex(ValueError, "ELF"):
            self.unpack(fixture_archive([("tailcat", b"not executable"), ("LICENSE", b"l"), ("README.md", b"r")]))

    def test_metadata_must_match_version_exact_schema_and_raw_executable(self):
        assets = fixture_assets()
        manifests = [b"not json", b"\xff", b"[]", b"null", b'{}',
                     json.dumps({"version": tailcat.VERSION, "sha256": tailcat.EXECUTABLE_SHA256}).encode("utf-16"),
                     b'{"version":"0.8.0","version":"0.8.0","sha256":"x"}',
                     json.dumps({"version": "other", "sha256": "a" * 64}).encode(),
                     json.dumps({"version": tailcat.VERSION, "sha256": 1}).encode(),
                     json.dumps({"version": tailcat.VERSION, "sha256": "A" * 64}).encode(),
                     json.dumps({"version": tailcat.VERSION, "sha256": "a" * 64, "url": "x"}).encode(),
                     json.dumps({"version": tailcat.VERSION, "sha256": "a" * 64}).encode()]
        for manifest in manifests:
            with self.subTest(manifest=manifest), self.assertRaisesRegex(ValueError, "metadata|SHA-256"):
                tailcat.validate_assets(assets | {"tailcat.json": manifest})
        changed = android_elf() + b"tampered"
        with self.assertRaisesRegex(ValueError, "SHA-256"):
            tailcat.validate_assets(assets | {"tailcat": changed})
        with self.assertRaisesRegex(ValueError, "pinned release"):
            tailcat.validate_assets(fixture_assets(changed))

    def test_required_assets_and_notices_cannot_be_omitted_or_replaced(self):
        assets = fixture_assets()
        for name in assets:
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "missing"):
                tailcat.validate_assets({key: value for key, value in assets.items() if key != name})
        for name in ("tailcat-LICENSE", "tailcat-THIRD_PARTY_NOTICES.md"):
            with self.subTest(name=name), self.assertRaisesRegex(ValueError, "notices differ"):
                tailcat.validate_assets(assets | {name: b"stripped notice"})
        with self.assertRaisesRegex(ValueError, "unexpected"):
            tailcat.validate_assets(assets | {tailcat.ARCHIVE_NAME: b"archive"})
        with self.assertRaisesRegex(ValueError, "size"):
            tailcat.validate_assets(assets | {"tailcat.json": b" " * 1025})


if __name__ == "__main__":
    unittest.main()
