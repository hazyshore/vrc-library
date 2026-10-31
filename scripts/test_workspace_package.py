"""将正式源码包安装到新建临时工程，验证公开 API、原生动画、脚本重载和 Play 生命周期。"""
from pathlib import Path
import argparse
import json
import shutil
import subprocess
import sys
import uuid


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--unity', type=Path, required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    project = root / 'build' / 'workspace-parity' / ('package-' + uuid.uuid4().hex[:10])
    project.mkdir(parents=True)
    (project / 'Assets' / 'Editor').mkdir(parents=True)
    (project / 'Packages').mkdir()
    (project / 'ProjectSettings').mkdir()
    (project / 'workspace-package-disposable.fixture').write_text('VRC workspace source package test only', encoding='utf-8')
    (project / 'Packages' / 'manifest.json').write_text('{"dependencies":{}}', encoding='utf-8')
    (project / 'ProjectSettings' / 'ProjectVersion.txt').write_text('m_EditorVersion: 2022.3.22f1\n', encoding='utf-8')
    shutil.copytree(root / 'desktop' / 'unity-plugin' / 'com.hazyshore.vrclib', project / 'Packages' / 'com.hazyshore.vrclib')
    shutil.copyfile(root / 'tests' / 'unity' / 'WorkspacePackageFixture.cs', project / 'Assets' / 'Editor' / 'WorkspacePackageFixture.cs')
    log = project / 'package-test.log'
    print('正式包临时工程：' + str(project), flush=True)
    result = subprocess.run([str(args.unity), '-projectPath', str(project), '-executeMethod', 'WorkspacePackageFixture.Run', '-logFile', str(log)], timeout=420)
    report_path = project / 'workspace-package-result.json'
    report = json.loads(report_path.read_text(encoding='utf-8')) if report_path.exists() else None
    # USS 语法错误不影响编译，但整张样式表都不生效，只有导入日志里看得到
    bad_style = [l for l in log.read_text(encoding='utf-8', errors='replace').splitlines() if '.uss (' in l and ('错误' in l or 'error' in l.lower())] if log.exists() else []
    if bad_style:
        print(chr(10).join(bad_style))
    if result.returncode or not report or report.get('error') or bad_style:
        if log.exists():
            lines = log.read_text(encoding='utf-8', errors='replace').splitlines()
            print('\n'.join(line for line in lines if any(word in line for word in ['PACKAGE_CHECK', 'Exception:', 'error CS', 'GUI Error', 'executeMethod']))[-10000:])
        raise SystemExit('正式源码包验证失败：' + str(log))
    print(json.dumps(report, ensure_ascii=False))
    (root / 'build' / 'workspace-enhancement' / 'last-package-project.txt').write_text(str(project), encoding='utf-8')


if __name__ == '__main__':
    if hasattr(sys.stdout, 'reconfigure'):
        sys.stdout.reconfigure(encoding='utf-8')
    main()
