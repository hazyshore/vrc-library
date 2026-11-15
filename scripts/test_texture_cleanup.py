"""编译插件，并在全新、可丢弃的 Unity 工程验证贴图清理。不会读取或修改用户的 Unity 工程。"""
from pathlib import Path
import argparse
import json
import subprocess
import sys
import uuid


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--unity', type=Path, required=True, help='已安装 Unity 的 Editor/Unity.exe')
    parser.add_argument('--suite', choices=['cleanup', 'workspace'], default='cleanup', help='临时工程测试套件')
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    build = root / 'build' / 'texture-cleanup'
    build.mkdir(parents=True, exist_ok=True)
    project = build / ('fixture-' + uuid.uuid4().hex[:10])
    # 只新建本项目 build 里的测试目录；不清理/复用已有目录，不碰 VCC/ALCOM 设置。
    assert project.resolve().is_relative_to((root / 'build').resolve())
    project.mkdir()
    (project / 'Assets' / 'Editor').mkdir(parents=True)
    (project / 'Packages').mkdir()
    (project / 'Packages' / 'manifest.json').write_text('{"dependencies":{}}', encoding='utf-8')
    (project / 'ProjectSettings').mkdir()
    (project / 'ProjectSettings' / 'ProjectVersion.txt').write_text('m_EditorVersion: 2022.3.22f1\n', encoding='utf-8')
    (project / 'texture-cleanup-disposable.fixture').write_text('VRC texture cleanup test only', encoding='utf-8')
    data = args.unity.parent / 'Data'
    refs = list((data / 'NetStandard' / 'ref' / '2.1.0').glob('*.dll')) + list((data / 'Managed' / 'UnityEngine').glob('*.dll'))
    sources = list((root / 'desktop' / 'unity-plugin' / 'com.hazyshore.vrclib' / 'Editor').glob('*.cs'))
    # PhysBoneMergeProbe 有自己的 VRChat SDK / NDMF 临时工程。
    sources += [p for p in (root / 'tests' / 'unity').glob('*.cs') if p.name != 'PhysBoneMergeProbe.cs']
    dll = project / 'Assets' / 'Editor' / 'TextureCleanupProbe.dll'
    # 用 DLL 运行探针，避免测试代码里的夹具路径被当成真实项目的动态加载引用。
    options = ['/nostdlib+', '/target:library', '/langversion:9', '/define:VRCLIB_CLEANUP_TESTS', '/out:' + str(dll)]
    options += ['/reference:' + str(p) for p in refs] + [str(p) for p in sources]
    rsp = project / 'compile.rsp'
    rsp.write_text('\n'.join('"' + p + '"' for p in options), encoding='utf-8')
    subprocess.run([str(data / 'NetCoreRuntime' / 'dotnet.exe'), str(data / 'DotNetSdkRoslyn' / 'csc.dll'), '/noconfig', '@' + str(rsp)], check=True)
    log = project / 'unity-test.log'
    print('临时测试工程：' + str(project), flush=True)
    entry = 'Hazyshore.VrcLibrary.Editor.' + ('WorkspaceAppearanceProbe' if args.suite == 'workspace' else 'TextureCleanupProbe') + '.Run'
    mode = [] if args.suite == 'workspace' else ['-batchmode', '-nographics']
    result = subprocess.run([str(args.unity)] + mode + ['-projectPath', str(project), '-executeMethod', entry, '-logFile', str(log)], timeout=600)
    report = project / ('workspace-test-result.json' if args.suite == 'workspace' else 'cleanup-test-result.json')
    if result.returncode != 0 or not report.exists():
        if log.exists():
            lines = log.read_text(encoding='utf-8', errors='replace').splitlines()
            relevant = [l for l in lines if any(k in l for k in ['CLEANUP_CHECK', 'WORKSPACE_CHECK', 'WORKSPACE_PARITY', 'Exception:', 'error CS', 'executeMethod', 'Cannot load', 'Could not'])]
            print('\n'.join(relevant[-35:]))
        raise SystemExit('Unity 临时工程测试失败，日志：' + str(log))
    print(json.dumps(json.loads(report.read_text(encoding='utf-8-sig')), ensure_ascii=False))
    (build / 'last-test-project.txt').write_text(str(project), encoding='utf-8')


if __name__ == '__main__':
    if hasattr(sys.stdout, 'reconfigure'):
        sys.stdout.reconfigure(encoding='utf-8')
    main()
