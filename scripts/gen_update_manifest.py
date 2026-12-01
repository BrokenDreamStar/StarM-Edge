#!/usr/bin/env python3
"""Generate the GitHub release update manifest for StarM-Edge.

Usage: python3 scripts/gen_update_manifest.py <release-dir> <tag>

The release workflow downloads all six platform archives into one directory,
then runs this script. It validates every archive and writes latest.json with:

  * archive size/sha256 (the file the updater downloads)
  * unpacked executable size/sha256 (what the updater installs)

The updater fetches it from
https://github.com/<repo>/releases/latest/download/latest.json, so checking for
updates never needs a GitHub API token or HTML scraping.
"""

from __future__ import annotations

import hashlib
import json
import re
import sys
import tarfile
import zipfile
from datetime import datetime, timezone
from pathlib import Path

PLATFORMS = (
    "darwin-arm64",
    "darwin-amd64",
    "linux-arm64",
    "linux-amd64",
    "windows-arm64",
    "windows-amd64",
)
TAG_RE = re.compile(r"^v(\d+)\.(\d+)\.(\d+)(?:-(\d+))?$")
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")


def fail(message: str) -> "NoReturn":
    print(f"\n[manifest] {message}\n", file=sys.stderr)
    sys.exit(1)


def archive_names(tag: str, platform: str) -> tuple[str, str]:
    if platform.startswith("windows-"):
        return f"starm-edge-{tag}-{platform}.zip", "starm-edge.exe"
    return f"starm-edge-{tag}-{platform}.tar.gz", "starm-edge"


def digest_file(path: Path) -> tuple[int, str]:
    hasher = hashlib.sha256()
    size = 0
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            size += len(chunk)
            hasher.update(chunk)
    return size, hasher.hexdigest()


def digest_bytes(data: bytes) -> tuple[int, str]:
    return len(data), hashlib.sha256(data).hexdigest()


def read_tar_gz(path: Path, executable: str) -> bytes:
    try:
        with tarfile.open(path, "r:gz") as archive:
            members = [m for m in archive.getmembers() if m.isfile()]
            names = [m.name for m in members]
            if names != [executable]:
                fail(f"{path.name} 里应当只有 {executable}，实际是 {names}")
            extracted = archive.extractfile(members[0])
            if extracted is None:
                fail(f"无法从 {path.name} 读取 {executable}")
            return extracted.read()
    except (tarfile.TarError, OSError) as exc:
        fail(f"读取 {path.name} 失败：{exc}")


def read_zip(path: Path, executable: str) -> bytes:
    try:
        with zipfile.ZipFile(path) as archive:
            names = [info.filename for info in archive.infolist() if not info.is_dir()]
            if names != [executable]:
                fail(f"{path.name} 里应当只有 {executable}，实际是 {names}")
            return archive.read(executable)
    except (zipfile.BadZipFile, OSError) as exc:
        fail(f"读取 {path.name} 失败：{exc}")


def executable_header_ok(data: bytes, platform: str) -> bool:
    if len(data) < 4:
        return False
    if platform.startswith("linux-"):
        return data[:4] == b"\x7fELF"
    if platform.startswith("darwin-"):
        return data[:4].hex() in {
            "cffaedfe",
            "feedfacf",
            "cefaedfe",
            "feedface",
            "cafebabe",
            "bebafeca",
            "cafebabf",
            "bfbafeca",
        }
    if platform.startswith("windows-"):
        return data[:2] == b"MZ"
    return False


def main() -> None:
    if len(sys.argv) != 3:
        fail("用法：python3 scripts/gen_update_manifest.py <release-dir> <tag>")

    release_dir = Path(sys.argv[1]).resolve()
    tag = sys.argv[2].strip()
    match = TAG_RE.match(tag)
    if not match:
        fail(f"发布 tag 非法：{tag}（应形如 v1.0.0 或 v1.0.0-2）")
    version = f"{int(match.group(1))}.{int(match.group(2))}.{int(match.group(3))}"

    if not release_dir.is_dir():
        fail(f"产物目录不存在：{release_dir}")

    assets = []
    for platform in PLATFORMS:
        archive_name, executable = archive_names(tag, platform)
        archive_path = release_dir / archive_name
        if not archive_path.is_file():
            fail(f"缺少 {platform} 的归档：{archive_name}")

        archive_size, archive_sha = digest_file(archive_path)
        if archive_size <= 0:
            fail(f"{archive_name} 为空")
        if "windows-" in platform:
            executable_bytes = read_zip(archive_path, executable)
        else:
            executable_bytes = read_tar_gz(archive_path, executable)

        executable_size, executable_sha = digest_bytes(executable_bytes)
        if executable_size <= 0:
            fail(f"{archive_name} 里的可执行文件为空")
        if not executable_header_ok(executable_bytes, platform):
            fail(f"{archive_name} 里的文件不是 {platform} 可执行程序")
        if not SHA256_RE.match(executable_sha):
            fail(f"{archive_name} 的可执行文件 sha256 非法")

        kind = "zip" if platform.startswith("windows-") else "tar.gz"
        assets.append(
            {
                "platform": platform,
                "name": executable,
                "size": executable_size,
                "sha256": executable_sha,
                "archive": {
                    "kind": kind,
                    "name": archive_name,
                    "size": archive_size,
                    "sha256": archive_sha,
                },
            }
        )
        ratio = 100 * archive_size / executable_size
        print(
            f"  {platform:<14} {archive_name}  {archive_size} B ({ratio:.0f}%)"
            f" -> {executable_size} B  sha256 {executable_sha[:12]}…"
        )

    manifest = {
        "schema": 1,
        "tag": tag,
        "version": version,
        "published_at": datetime.now(timezone.utc).isoformat().replace("+00:00", "Z"),
        "assets": assets,
    }
    output = release_dir / "latest.json"
    output.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(f"\n[manifest] 已生成 {output}（{len(assets)} 个平台，tag {tag}）")


if __name__ == "__main__":
    main()
