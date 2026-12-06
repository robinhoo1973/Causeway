#!/usr/bin/env python3
"""Build Causeway .deb, .rpm and .tar.gz release packages."""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import tarfile
import tempfile
from pathlib import Path

RPM_ARCH = {"amd64": "x86_64", "arm64": "aarch64"}
SIZES = (16, 24, 32, 48, 64, 128, 256, 512)


def run(args: list[str], cwd: Path | None = None) -> None:
    subprocess.run(args, check=True, cwd=cwd)


def stage(root: Path, binary: Path, docs: Path) -> None:
    root.chmod(0o755)
    bindir = root / "usr/bin"
    bindir.mkdir(parents=True)
    shutil.copy2(binary, bindir / "causeway")
    (bindir / "causeway").chmod(0o755)
    shutil.copy2(docs / "packaging/deb/causeway-gui", bindir / "causeway-gui")
    (bindir / "causeway-gui").chmod(0o755)
    os.symlink("causeway", bindir / "causeway-askpass")

    systemd = root / "usr/lib/systemd/system"
    systemd.mkdir(parents=True)
    for name in ("causeway.service", "causewayd.service"):
        shutil.copy2(docs / "packaging/deb" / name, systemd / name)

    apps = root / "usr/share/applications"
    apps.mkdir(parents=True)
    shutil.copy2(docs / "packaging/deb/causeway.desktop", apps / "causeway.desktop")

    for size in SIZES:
        dst = root / f"usr/share/icons/hicolor/{size}x{size}/apps/causeway.png"
        dst.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(docs / f"packaging/icons/causeway-{size}.png", dst)
    scalable = root / "usr/share/icons/hicolor/scalable/apps"
    scalable.mkdir(parents=True)
    shutil.copy2(docs / "packaging/icons/causeway.svg", scalable / "causeway.svg")

    docdir = root / "usr/share/doc/causeway"
    docdir.mkdir(parents=True)
    for name, target in (
        ("README.md", "README.md"),
        ("NOTICE.md", "NOTICE.md"),
        ("LICENSE", "copyright"),
        ("internal/gui/assets/LICENSE-CausewaySans.txt", "LICENSE-CausewaySans.txt"),
    ):
        shutil.copy2(docs / name, docdir / target)


def write_build_info(path: Path, version: str, build: str, tag: str, arch: str) -> None:
    path.write_text(json.dumps({
        "name": "causeway",
        "version": version,
        "build": build,
        "tag": tag,
        "platform": "linux",
        "arch": arch,
    }, ensure_ascii=False) + "\n", encoding="utf-8")


def make_tarball(out: Path, binary: Path, docs: Path, version: str, build: str, tag: str, arch: str) -> Path:
    safe_arch = arch
    target = out / f"causeway_{version}-r{build}_linux_{safe_arch}.tar.gz"
    work = Path(tempfile.mkdtemp(prefix="causeway-tar-"))
    try:
        base = work / f"causeway_{version}-r{build}_linux_{safe_arch}"
        base.mkdir()
        shutil.copy2(binary, base / "causeway")
        (base / "causeway").chmod(0o755)
        for name, target in (
            ("README.md", "README.md"),
            ("LICENSE", "LICENSE"),
            ("NOTICE.md", "NOTICE.md"),
            ("internal/gui/assets/LICENSE-CausewaySans.txt", "LICENSE-CausewaySans.txt"),
        ):
            shutil.copy2(docs / name, base / target)
        write_build_info(base / "build-info.json", version, build, tag, arch)
        with tarfile.open(target, "w:gz") as archive:
            archive.add(base, arcname=base.name)
    finally:
        shutil.rmtree(work, ignore_errors=True)
    return target


def make_deb(root: Path, out: Path, version: str, build: str, arch: str, docs: Path) -> Path:
    control = root / "DEBIAN"
    control.mkdir(parents=True)
    for name in ("postinst", "prerm", "postrm"):
        shutil.copy2(docs / "packaging/deb" / name, control / name)
        (control / name).chmod(0o755)
    installed = sum(path.stat().st_size for path in root.rglob("*") if path.is_file())
    (control / "control").write_text(f"""Package: causeway
Version: {version}-r{build}
Section: net
Priority: optional
Architecture: {arch}
Installed-Size: {max(1, installed // 1024)}
Depends: libc6 (>= 2.34), libgl1, libx11-6, libxcursor1, libxrandr2, libxinerama1, libxi6, libxxf86vm1, libxkbcommon0, libwayland-client0, libffi8, sudo | pkexec
Recommends: ca-certificates
Maintainer: robinhoo1973 <robinhoo1973@users.noreply.github.com>
Homepage: https://github.com/robinhoo1973/Causeway
Description: Cross-platform network path console
 Causeway manages trojan/vless/vmess/ss/hysteria2/tuic/socks/http nodes,
 five-mode split routing, user policy, rule sources, DNS takeover and
 company/home/hotel/unknown network policies.
 .
 sing-box 1.14.6 is embedded; no separate engine is required.
""", encoding="utf-8")
    target = out / f"causeway_{version}-r{build}_linux_{arch}.deb"
    run(["dpkg-deb", "--root-owner-group", "--build", str(root), str(target)])
    return target


def make_rpm(root: Path, out: Path, version: str, build: str, arch: str, docs: Path) -> Path:
    rpm_arch = RPM_ARCH[arch]
    top = Path(tempfile.mkdtemp(prefix="causeway-rpm-"))
    try:
        for name in ("BUILD", "BUILDROOT", "RPMS", "SOURCES", "SPECS", "SRPMS"):
            (top / name).mkdir()
        shutil.copytree(root, top / "SOURCES/root", symlinks=True, ignore=shutil.ignore_patterns("DEBIAN"))
        spec = top / "SPECS/causeway.spec"
        post = (docs / "packaging/deb/postinst").read_text(encoding="utf-8").replace("%", "%%")
        spec.write_text(f"""%global debug_package %{{nil}}
Name: causeway
Version: {version}
Release: r{build}
Summary: Cross-platform network path console
License: GPL-3.0-only
URL: https://github.com/robinhoo1973/Causeway
BuildArch: {rpm_arch}
%description
Causeway manages nodes, split routing, rule sources, DNS takeover and
LAN gateway policy. sing-box is embedded in the causeway binary.
%install
cp -a %{{_sourcedir}}/root/. %{{buildroot}}/
%post
{post}
%preun
if [ "$1" -eq 0 ]; then
  systemctl disable --now causeway.service causewayd.service 2>/dev/null || true
fi
%files
/usr/bin/causeway
/usr/bin/causeway-gui
/usr/bin/causeway-askpass
/usr/lib/systemd/system/causeway.service
/usr/lib/systemd/system/causewayd.service
/usr/share/applications/causeway.desktop
/usr/share/icons/hicolor
/usr/share/doc/causeway
""", encoding="utf-8")
        run(["rpmbuild", "-bb", "--target", rpm_arch, "--define", f"_topdir {top}", "--define", f"_dbpath {top}/rpmdb", str(spec)])
        candidate = next((top / "RPMS" / rpm_arch).glob("causeway-*.rpm"))
        target = out / f"causeway_{version}-r{build}_linux_{arch}.rpm"
        shutil.copy2(candidate, target)
        return target
    finally:
        shutil.rmtree(top, ignore_errors=True)


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--binary", default="dist/causeway")
    parser.add_argument("--version", required=True)
    parser.add_argument("--build", required=True)
    parser.add_argument("--tag", default="")
    parser.add_argument("--arch", required=True, choices=sorted(RPM_ARCH))
    parser.add_argument("--output", default="dist")
    parser.add_argument("--docs-root", default=".")
    args = parser.parse_args()
    binary = Path(args.binary).resolve()
    docs = Path(args.docs_root).resolve()
    out = Path(args.output).resolve()
    out.mkdir(parents=True, exist_ok=True)
    if not binary.is_file():
        raise SystemExit(f"missing binary: {binary}")
    root = Path(tempfile.mkdtemp(prefix="causeway-stage-"))
    try:
        stage(root, binary, docs)
        targets = [
            make_tarball(out, binary, docs, args.version, args.build, args.tag, args.arch),
            make_deb(root, out, args.version, args.build, args.arch, docs),
            make_rpm(root, out, args.version, args.build, args.arch, docs),
        ]
    finally:
        shutil.rmtree(root, ignore_errors=True)
    for target in targets:
        print(target.name)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
