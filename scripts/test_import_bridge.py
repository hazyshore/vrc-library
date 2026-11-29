"""Compile the production import bridge and exercise recovery in a disposable Unity project."""
from pathlib import Path
import json
import subprocess
import uuid

root = Path(__file__).resolve().parents[1]
unity = Path('C:/Program Files/Unity/Hub/Editor/2022.3.22f1/Editor/Unity.exe')
project = root / 'build' / 'import-bridge' / ('fixture-' + uuid.uuid4().hex[:10])
assert project.resolve().is_relative_to((root / 'build').resolve())
for folder in ['Assets/Editor', 'Packages', 'ProjectSettings']:
    (project / folder).mkdir(parents=True, exist_ok=True)
(project / 'import-bridge-disposable.fixture').write_text('Disposable import bridge test', encoding='utf-8')
(project / 'Packages/manifest.json').write_text('{"dependencies":{}}', encoding='utf-8')
(project / 'ProjectSettings/ProjectVersion.txt').write_text('m_EditorVersion: 2022.3.22f1\n', encoding='utf-8')
data = unity.parent / 'Data'
refs = list((data / 'NetStandard/ref/2.1.0').glob('*.dll')) + list((data / 'Managed/UnityEngine').glob('*.dll'))
sources = [root / 'desktop/unity-plugin/com.hazyshore.vrclib/Editor/PackageImportBridge.cs', root / 'tests/unity/PackageImportBridgeProbe.cs']
args = ['/nostdlib+', '/target:library', '/langversion:9', '/out:' + str(project / 'Assets/Editor/ImportProbe.dll')]
args += ['/reference:' + str(p) for p in refs] + [str(p) for p in sources]
rsp = project / 'compile.rsp'
rsp.write_text('\n'.join('"' + a + '"' for a in args), encoding='utf-8')
subprocess.run([str(data / 'NetCoreRuntime/dotnet.exe'), str(data / 'DotNetSdkRoslyn/csc.dll'), '/noconfig', '@' + str(rsp)], check=True)
production = project / 'production.rsp'
production_args = ['/nostdlib+', '/target:library', '/langversion:9', '/out:' + str(project / 'ProductionPlugin.dll')] + ['/reference:' + str(p) for p in refs] + [str(p) for p in (root / 'desktop/unity-plugin/com.hazyshore.vrclib/Editor').glob('*.cs')]
production.write_text('\n'.join('"' + a + '"' for a in production_args), encoding='utf-8')
subprocess.run([str(data / 'NetCoreRuntime/dotnet.exe'), str(data / 'DotNetSdkRoslyn/csc.dll'), '/noconfig', '@' + str(production)], check=True)
log = project / 'unity-test.log'
print('Fixture: ' + str(project), flush=True)
startup = subprocess.STARTUPINFO()
startup.dwFlags |= subprocess.STARTF_USESHOWWINDOW
startup.wShowWindow = 0
result = subprocess.run([str(unity), '-batchmode', '-nographics', '-projectPath', str(project), '-executeMethod', 'Hazyshore.VrcLibrary.Editor.PackageImportBridgeProbe.Run', '-logFile', str(log)], startupinfo=startup, timeout=240)
report = project / 'import-result.json'
if result.returncode or not report.exists():
    print('\n'.join(line for line in log.read_text(encoding='utf-8', errors='replace').splitlines() if any(word in line for word in ['IMPORT_CHECK', 'Exception', 'error CS', 'executeMethod']))[-8000:])
    raise SystemExit('Import bridge fixture failed')
print(json.dumps(json.loads(report.read_text(encoding='utf-8')), ensure_ascii=False))
