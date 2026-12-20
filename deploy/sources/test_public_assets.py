"""Exercise public asset publication and verification on local temporary files."""

import os
import stat
import sys
import tempfile
import unittest
from contextlib import ExitStack
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import deploy  # noqa: E402


def directory(path, mode=0o755):
    path.mkdir(parents=True)
    path.chmod(mode)
    return path


def asset(path, data=b"asset", mode=0o644):
    path.write_bytes(data)
    path.chmod(mode)
    return path


def entry_state(path):
    # Ignore access times. Keep inode and timestamps to catch same-byte rewrites.
    info = path.lstat()
    data = path.read_bytes() if stat.S_ISREG(info.st_mode) else None
    return info.st_ino, info.st_mode, info.st_mtime_ns, info.st_ctime_ns, data


def snapshot(root):
    return {path.relative_to(root): entry_state(path) for path in root.rglob("*")}


class PublicAssetsTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tmp = Path(temporary.name)
        self.staging = directory(self.tmp / "staging")
        self.destination = directory(self.tmp / "public")
        self.ops = deploy.Ops()

    def publish(self, count=1, **options):
        digest = self.ops.publish_assets(str(self.staging), str(self.destination), count, **options)
        self.assertRegex(digest, r"\A[0-9a-f]{64}\Z")
        return digest

    def assert_rejected_unchanged(self, count=1):
        before = snapshot(self.tmp)
        for verify_only in (False, True):
            with self.subTest(verify_only=verify_only):
                with self.assertRaises(deploy.DeployError):
                    self.publish(count, verify_only=verify_only)
                self.assertEqual(before, snapshot(self.tmp))

    def test_new_files_and_nested_directories_have_public_modes_under_both_umasks(self):
        asset(self.staging / "app.js", mode=0o600)
        nested = directory(self.staging / "fonts" / "icons", 0o700)
        asset(nested / "small.woff2", b"\x00\xff", 0o600)
        source = snapshot(self.staging)
        for mask in (0o077, 0o022):
            with self.subTest(umask=oct(mask)):
                self.destination = directory(self.tmp / f"public-{mask:o}")
                previous = os.umask(mask)
                try:
                    digest = self.publish(2)
                finally:
                    restored_from = os.umask(previous)
                self.assertEqual(mask, restored_from)
                self.assertEqual(source, snapshot(self.staging))
                for relative in ("fonts", "fonts/icons"):
                    mode = (self.destination / relative).lstat().st_mode
                    self.assertTrue(stat.S_ISDIR(mode), relative)
                    self.assertEqual(0o755, stat.S_IMODE(mode), relative)
                for relative, data in (("app.js", b"asset"), ("fonts/icons/small.woff2", b"\x00\xff")):
                    path = self.destination / relative
                    mode = path.lstat().st_mode
                    self.assertTrue(stat.S_ISREG(mode), relative)
                    self.assertEqual(0o644, stat.S_IMODE(mode), relative)
                    self.assertEqual(data, path.read_bytes())
                before = snapshot(self.tmp)
                self.assertEqual(digest, self.publish(2, verify_only=True))
                self.assertEqual(before, snapshot(self.tmp))

    def test_digest_depends_on_relative_paths_and_bytes_only(self):
        listdir = os.listdir

        def publish_set(name, files, *, reverse=False):
            self.staging = directory(self.tmp / name / "export")
            self.destination = directory(self.tmp / name / "public")
            for relative, data in files:
                path = self.staging / relative
                path.parent.mkdir(exist_ok=True)
                asset(path, data)

            def ordered(path):
                return sorted(listdir(path), reverse=reverse)

            with mock.patch.object(os, "listdir", ordered):
                return self.publish(len(files))

        files = [("a/app.js", b"one"), ("b/app.js", b"two")]
        digest = publish_set("first", files)
        self.assertEqual(digest, publish_set("reordered", files[::-1], reverse=True))
        self.assertNotEqual(digest, publish_set("changed", [files[0], ("b/app.js", b"six")]))
        self.assertNotEqual(digest, publish_set("moved", [files[0], ("c/app.js", b"two")]))
        self.assertNotEqual(digest, publish_set("swapped", [("a/app.js", b"two"), ("b/app.js", b"one")]))

    def test_reuse_preserves_identical_file_and_traversable_directory(self):
        asset(directory(self.staging / "js") / "app.js")
        existing = directory(self.destination / "js", 0o711)
        same = asset(existing / "app.js", mode=0o444)
        os.utime(same, (1, 1))
        before = snapshot(self.tmp)
        digest = self.publish()
        self.assertEqual(before, snapshot(self.tmp))
        self.assertEqual(digest, self.publish(verify_only=True))
        self.assertEqual(before, snapshot(self.tmp))

    def test_appending_preserves_unrelated_files_and_excludes_them_from_digest(self):
        asset(self.staging / "new.js")
        old = asset(self.destination / "old.js", b"previous", 0o600)
        before = entry_state(old)
        digest = self.publish()
        self.assertEqual(digest, self.publish(verify_only=True))
        self.assertEqual(before, entry_state(old))
        self.destination = directory(self.tmp / "empty")
        self.assertEqual(digest, self.publish())

    def test_same_name_with_different_bytes_is_a_conflict(self):
        asset(self.staging / "app.js", b"new")
        asset(self.destination / "app.js", b"old")
        self.assert_rejected_unchanged()

    def test_owner_readable_file_is_not_publicly_readable(self):
        asset(self.staging / "app.js")
        asset(self.destination / "app.js", mode=0o600)
        self.assert_rejected_unchanged()

    def test_non_traversable_existing_directories_are_not_opened_up(self):
        asset(directory(self.staging / "js") / "app.js")
        nested = directory(self.destination / "js")
        asset(nested / "app.js")
        for path in (self.destination, nested):
            with self.subTest(directory=path.name):
                path.chmod(0o700)
                try:
                    self.assert_rejected_unchanged()
                finally:
                    path.chmod(0o755)

    def test_export_count_must_match_even_when_files_already_exist(self):
        for root in (self.staging, self.destination):
            asset(root / "app.js")
            asset(root / "app.css")
        for count in (1, 3):
            with self.subTest(expected_count=count):
                self.assert_rejected_unchanged(count)

    def test_verify_only_does_not_recreate_missing_file_or_parent(self):
        asset(directory(self.staging / "js") / "app.js")
        nested = directory(self.destination / "js")
        for missing in ("file", "directory"):
            with self.subTest(missing=missing):
                if missing == "directory":
                    nested.rmdir()
                before = snapshot(self.tmp)
                with self.assertRaises(deploy.DeployError):
                    self.publish(verify_only=True)
                self.assertEqual(before, snapshot(self.tmp))

    def test_symlinks_to_matching_files_and_directories_are_rejected_on_either_side(self):
        outside = directory(self.tmp / "outside")
        target = asset(outside / "app.js")
        for side in ("staging", "public"):
            for kind in ("file", "directory"):
                with self.subTest(side=side, kind=kind):
                    root = self.tmp / f"{side}-{kind}"
                    self.staging = directory(root / "staging")
                    self.destination = directory(root / "public")
                    linked, plain = self.staging, self.destination
                    if side == "public":
                        linked, plain = plain, linked
                    asset(directory(plain / "js") / "app.js")
                    if kind == "directory":
                        (linked / "js").symlink_to(outside, target_is_directory=True)
                    else:
                        (directory(linked / "js") / "app.js").symlink_to(target)
                    self.assert_rejected_unchanged()
                    if side == "staging":
                        # Silently skipping the link would now leave the expected count.
                        asset(self.staging / "valid.js")
                        asset(self.destination / "valid.js")
                        self.assert_rejected_unchanged()

    def test_publish_does_not_create_files_through_a_directory_symlink(self):
        asset(directory(self.staging / "js") / "new.js")
        outside = directory(self.tmp / "outside")
        (self.destination / "js").symlink_to(outside, target_is_directory=True)
        self.assert_rejected_unchanged()

    def test_publisher_cannot_overwrite_a_concurrent_writer(self):
        asset(self.staging / "app.js")
        other = self.destination / "app.js"
        link = os.link

        def competing_writer(*args, **kwargs):
            asset(other, b"other")
            link(*args, **kwargs)

        with mock.patch.object(os, "link", side_effect=competing_writer):
            with self.assertRaises(deploy.DeployError):
                self.publish()
        self.assertEqual(b"other", other.read_bytes())
        self.assertEqual([other], list(self.destination.iterdir()))

    def test_hard_links_and_special_files_are_rejected(self):
        original = asset(self.tmp / "original")
        item = self.staging / "app.js"
        os.link(original, item)
        self.assert_rejected_unchanged()
        item.unlink()
        os.mkfifo(item)
        self.assert_rejected_unchanged()
        item.unlink()
        asset(item)
        os.link(original, self.destination / "app.js")
        self.assert_rejected_unchanged()

    def test_export_and_public_roots_cannot_be_links(self):
        for base in (self.staging, self.destination):
            with self.subTest(root=base.name):
                old = base.rename(self.tmp / (base.name + "-saved"))
                base.symlink_to(old, target_is_directory=True)
                try:
                    for root in (self.staging, self.destination):
                        asset(root / "app.js")
                    self.assert_rejected_unchanged()
                finally:
                    base.unlink()
                    old.rename(base)

    def test_dry_run_neither_reads_nor_creates_directories(self):
        ops = deploy.Ops(dry_run=True, log=lambda message: None)
        staging = str(self.tmp / "missing-export")
        destination = str(self.tmp / "missing-public")
        before = snapshot(self.tmp)
        with ExitStack() as stack:
            for name in ("os.stat", "os.lstat", "os.access", "os.listdir", "os.scandir", "os.open", "os.mkdir",
                         "builtins.open", "io.open"):
                stack.enter_context(mock.patch(name, side_effect=AssertionError(name)))
            for verify_only in (False, True):
                with self.subTest(verify_only=verify_only):
                    result = ops.publish_assets(staging, destination, 1, verify_only=verify_only)
                    self.assertRegex(result, r"\A(?:[0-9a-f]{64})?\Z")
        self.assertEqual(before, snapshot(self.tmp))


if __name__ == "__main__":
    unittest.main()
