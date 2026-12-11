"""Compare the VRChat SDK Build & Test action with the public Avatar builder API."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
from uuid import uuid4
from zipfile import ZipFile


SDK = {"com.vrchat.base": "3.10.6", "com.vrchat.avatars": "3.10.6"}
NDMF = {
    "nadena.dev.ndmf": "1.14.8",
    "nadena.dev.modular-avatar": "1.18.7",
    "com.anatawa12.avatar-optimizer": "1.9.22",
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--unity", required=True, type=Path, help="Unity 2022.3.22f1 的 Unity.exe")
    parser.add_argument("--vpm-cache", type=Path, default=Path(os.environ["LOCALAPPDATA"]) / "VRChatCreatorCompanion/Repos")
    parser.add_argument("--with-ndmf", action="store_true", help="同时测试 Modular Avatar 与 Avatar Optimizer")
    args = parser.parse_args()

    packages = SDK | NDMF if args.with_ndmf else SDK
    archives = {
        name: args.vpm_cache / name / f"vrc-get-{name}-{version}.zip"
        for name, version in packages.items()
    }
    missing = [str(path) for path in [args.unity, *archives.values()] if not path.is_file()]
    if missing:
        parser.error("缺少文件\n" + "\n".join(missing))

    root = Path(__file__).resolve().parents[1]
    template = root / "desktop/third_party/alcom-templates/avatars-2022.3.22f1"
    project = root / "build" / f"avatar-build-{uuid4().hex[:8]}"
    project.mkdir(parents=True)
    shutil.copytree(template / "ProjectSettings", project / "ProjectSettings")
    shutil.copytree(template / "Assets", project / "Assets")
    editor = project / "Assets/Editor"
    editor.mkdir(exist_ok=True)
    shutil.copyfile(root / "tests/unity/avatar-build/AvatarBuildProbe.cs", editor / "AvatarBuildProbe.cs")
    package_dir = project / "Packages"
    package_dir.mkdir()
    manifest = json.loads((template / "Packages/manifest.json").read_text(encoding="utf-8"))
    manifest["dependencies"]["com.unity.timeline"] = "1.7.6"
    (package_dir / "manifest.json").write_text(json.dumps(manifest, indent=2), encoding="utf-8")
    for name, archive in archives.items():
        with ZipFile(archive) as source:
            source.extractall(package_dir / name)
    if args.with_ndmf:
        (project / "with-ndmf.txt").touch()
    print(project, flush=True)

    log = project / "comparison.log"
    result = subprocess.run(
        [str(args.unity.resolve()), "-batchmode", "-force-d3d11", "-projectPath", str(project),
         "-executeMethod", "AvatarBuildProbe.Run", "-logFile", str(log)],
        creationflags=subprocess.CREATE_NO_WINDOW, timeout=600,
    )
    lines = log.read_text(encoding="utf-8", errors="replace").splitlines() if log.exists() else []
    for line in lines:
        if line.startswith("AVATAR_BENCH ") or any(word in line for word in ("error CS", "Exception:")):
            print(line)
    if result.returncode or "AVATAR_BENCH PASS" not in lines:
        raise SystemExit(f"临时工程测试失败，日志位于 {log}")


if __name__ == "__main__":
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
    main()
