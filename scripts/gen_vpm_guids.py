"""从 vrc-get 的包缓存里提取常用 VPM 包的着色器 / 脚本 GUID，生成 desktop/vpm-guids.json。

桌面版「导入到工程」检查依赖时用：素材里的材质（m_Shader）、预制体（m_Script）按 GUID 引用着色器和脚本，
对上这张表就知道缺的是哪个包。运行时桌面版还会再扫一遍本机的包缓存（packages_guid.go），这张表是保底。

用法：python -I scripts/gen_vpm_guids.py   （读 %LOCALAPPDATA%\\VRChatCreatorCompanion\\Repos，只读）
"""
import json
import os
import re
import sys
import zipfile

REPOS = os.path.join(os.environ["LOCALAPPDATA"], "VRChatCreatorCompanion", "Repos")
OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "desktop", "vpm-guids.json")

# 包名 → 所在仓库（VRChat 官方仓库是内置的，填空）
PACKAGES = {
    "com.vrchat.base": "",
    "com.vrchat.avatars": "",
    "jp.lilxyzw.liltoon": "https://lilxyzw.github.io/vpm-repos/vpm.json",
    "com.poiyomi.toon": "https://poiyomi.github.io/vpm/index.json",
    "com.poiyomi.thryeditor": "https://poiyomi.github.io/vpm/index.json",
    "nadena.dev.modular-avatar": "https://vpm.nadena.dev/vpm.json",
    "nadena.dev.ndmf": "https://vpm.nadena.dev/vpm.json",
}
KINDS = (".shader", ".cs", ".dll", ".cginc", ".hlsl", ".compute", ".shadergraph")
GUID = re.compile(rb"^guid: ([0-9a-f]{32})", re.M)


def version_key(name):
    m = re.search(r"-(\d+(?:\.\d+)*)\.zip$", name)
    return [int(x) for x in m.group(1).split(".")] if m else []


def main():
    out = {}
    for pkg, repo in PACKAGES.items():
        folder = os.path.join(REPOS, pkg)
        zips = sorted((f for f in os.listdir(folder) if f.endswith(".zip")), key=version_key) if os.path.isdir(folder) else []
        if not zips:
            print("没有缓存，跳过：" + pkg, file=sys.stderr)
            continue
        guids = set()
        display = pkg
        with zipfile.ZipFile(os.path.join(folder, zips[-1])) as z:
            for info in z.infolist():
                name = info.filename
                if name == "package.json":
                    display = json.loads(z.read(info)).get("displayName") or pkg
                if name.endswith(".meta") and name[:-5].lower().endswith(KINDS):
                    m = GUID.search(z.read(info))
                    if m:
                        guids.add(m.group(1).decode())
        out[pkg] = {"name": display, "repo": repo, "guids": sorted(guids)}
        print(f"{pkg}: {zips[-1]}，{len(guids)} 个", file=sys.stderr)
    with open(OUT, "w", encoding="utf-8", newline="\n") as f:
        json.dump(out, f, ensure_ascii=False, separators=(",", ":"), sort_keys=True)
        f.write("\n")


if __name__ == "__main__":
    main()
