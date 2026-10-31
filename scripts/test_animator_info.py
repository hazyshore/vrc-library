"""Compile the production editor code and test Animator information in an isolated Unity project."""
from pathlib import Path
import argparse
import json
import subprocess
import shutil
import uuid


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--unity', type=Path, required=True)
    parser.add_argument('--rats-reference', type=Path)
    parser.add_argument('--harmony', type=Path)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    project = root / 'build' / 'animator-info' / ('fixture-' + uuid.uuid4().hex[:10])
    for path in ['Assets/Editor', 'Packages', 'ProjectSettings']:
        (project / path).mkdir(parents=True, exist_ok=True)
    (project / 'animator-info-disposable.fixture').write_text('VRC animator info test only', encoding='utf-8')
    (project / 'Packages/manifest.json').write_text('{"dependencies":{"com.unity.modules.animation":"1.0.0"}}', encoding='utf-8')
    (project / 'ProjectSettings/ProjectVersion.txt').write_text('m_EditorVersion: 2022.3.22f1\n', encoding='utf-8')
    data = args.unity.parent / 'Data'
    refs = list((data / 'NetStandard/ref/2.1.0').glob('*.dll')) + list((data / 'Managed/UnityEngine').glob('*.dll'))
    if args.rats_reference:
        if not args.harmony:
            parser.error('--rats-reference requires --harmony')
        source_dir = project / 'rats-test-source'
        source_dir.mkdir()
        originals = []
        for original in (args.rats_reference / 'Editor').glob('*.cs'):
            text = original.read_text(encoding='utf-8-sig')
            text = text.replace('RATS.PreferencesSerialized', 'vrclib.tests.' + project.name + '.RATS')
            if original.name == 'RATSGUI.cs':
                # The fixture DLL is already built with the correct define. Do not change
                # project defines or the user's preferences during a compatibility test.
                start = text.index('static RATSDefineHandler()')
                opening = text.index('{', start)
                end, depth = opening, 1
                while depth:
                    end += 1
                    depth += (text[end] == '{') - (text[end] == '}')
                text = text[:opening] + '{}' + text[end + 1:]
            if original.name == 'RATS.cs':
                # Run the actual upstream display patches, without unrelated editing patches.
                text = text.replace('harmonyInstance.PatchAll();', '\n'.join(
                    'harmonyInstance.CreateClassProcessor(typeof(RATS).GetNestedType("' + name + '", BindingFlags.NonPublic)).Patch();'
                    for name in ['PatchAnimatorLabels', 'PatchLayerWriteDefaultsIndicator', 'PatchAnimatorParameterVisuals']))
            destination = source_dir / original.name
            destination.write_text(text, encoding='utf-8')
            originals.append(destination)
        shutil.copytree(args.rats_reference / 'Editor/Resources', project / 'Assets/RatsTestResources')
        shutil.copyfile(args.harmony, project / 'Assets/Editor/0Harmony.dll')
        options_rats = ['/nostdlib+', '/target:library', '/langversion:9', '/define:UNITY_EDITOR,RATS_HARMONY', '/out:' + str(project / 'Assets/Editor/RatsDisplayReference.dll')]
        options_rats += ['/reference:' + str(p) for p in refs]
        options_rats += ['/reference:' + str(data / 'NetStandard/compat/2.1.0/shims/netfx/mscorlib.dll')]
        options_rats += ['/reference:' + str(data / 'Managed/UnityEditor.Graphs.dll'), '/reference:' + str(args.harmony)]
        options_rats += [str(p) for p in originals]
        rats_rsp = project / 'rats-compile.rsp'
        rats_rsp.write_text('\n'.join('"' + p + '"' for p in options_rats), encoding='utf-8')
        subprocess.run([str(data / 'NetCoreRuntime/dotnet.exe'), str(data / 'DotNetSdkRoslyn/csc.dll'), '/noconfig', '@' + str(rats_rsp)], check=True)
        (project / 'rats-display-reference.fixture').write_text('actual upstream display patches with isolated preferences', encoding='utf-8')
    sources = list((root / 'desktop/unity-plugin/com.hazyshore.vrclib/Editor').glob('*.cs'))
    sources.append(root / 'tests/unity/AnimatorInfoProbe.cs')
    dll = project / 'Assets/Editor/AnimatorInfoProbe.dll'
    options = ['/nostdlib+', '/target:library', '/langversion:9', '/out:' + str(dll)]
    options += ['/reference:' + str(p) for p in refs] + [str(p) for p in sources]
    rsp = project / 'compile.rsp'
    rsp.write_text('\n'.join('"' + p + '"' for p in options), encoding='utf-8')
    subprocess.run([str(data / 'NetCoreRuntime/dotnet.exe'), str(data / 'DotNetSdkRoslyn/csc.dll'), '/noconfig', '@' + str(rsp)], check=True)
    log = project / 'animator-info.log'
    print('Animator fixture: ' + str(project), flush=True)
    result = subprocess.run([str(args.unity), '-projectPath', str(project), '-executeMethod', 'Hazyshore.VrcLibrary.Editor.AnimatorInfoProbe.Run', '-logFile', str(log)], timeout=420)
    report_file = project / 'animator-info-result.json'
    report = json.loads(report_file.read_text(encoding='utf-8')) if report_file.exists() else None
    log_text = log.read_text(encoding='utf-8', errors='replace') if log.exists() else ''
    gui_error = any(s in log_text for s in ['GUI Error', 'GUIStateObj is deleted', 'Animator 图信息叠加不可用'])
    if result.returncode or not report or report.get('error') or gui_error:
        if log.exists():
            print('\n'.join(line for line in log.read_text(encoding='utf-8', errors='replace').splitlines() if any(s in line for s in ['ANIMATOR_CHECK', 'Exception:', 'error CS', 'GUI Error', 'executeMethod', '[VRC']))[-10000:])
        raise SystemExit('Animator info test failed: ' + str(log))
    print(json.dumps(report, ensure_ascii=False))
    (root / 'build/animator-info/last-test-project.txt').write_text(str(project), encoding='utf-8')


if __name__ == '__main__':
    main()
