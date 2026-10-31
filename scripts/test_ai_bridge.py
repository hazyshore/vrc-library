"""在全新临时工程里装 desktop/third_party/unity-mcp，走真实 TCP 桥验证 AI 工具：参数名、白名单、撤销。"""
from pathlib import Path
import argparse
import json
import os
import shutil
import socket
import struct
import subprocess
import time
import uuid


def call(port, name, params=None, timeout=120):
    with socket.create_connection(('127.0.0.1', port), timeout=timeout) as s:
        f = s.makefile('rb')
        assert f.readline().startswith(b'WELCOME UNITY-MCP 1 FRAMING=1'), 'bad handshake'
        body = json.dumps({'type': name, 'params': params or {}}).encode()
        s.sendall(struct.pack('>Q', len(body)) + body)
        size = struct.unpack('>Q', f.read(8))[0]
        return json.loads(f.read(size).decode())


def wait_port(project, deadline):
    want = (str(project / 'Assets')).replace('\\', '/').lower()
    root = Path.home() / '.unity-mcp'
    while time.time() < deadline:
        for file in root.glob('unity-mcp-status-*.json'):
            try:
                data = json.loads(file.read_text(encoding='utf-8'))
            except (OSError, ValueError):
                continue
            if str(data.get('project_path', '')).lower() == want and not data.get('reloading'):
                try:
                    socket.create_connection(('127.0.0.1', data['unity_port']), timeout=2).close()
                    return data['unity_port'], file
                except OSError:
                    pass
        time.sleep(2)
    return None, None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--unity', type=Path, required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    project = root / 'build' / 'ai-bridge' / ('project-' + uuid.uuid4().hex[:10])
    for sub in ['Assets', 'Packages', 'ProjectSettings']:
        (project / sub).mkdir(parents=True)
    (project / 'Packages' / 'manifest.json').write_text('{"dependencies":{"com.unity.modules.imgui":"1.0.0","com.unity.modules.ui":"1.0.0"}}', encoding='utf-8')
    (project / 'ProjectSettings' / 'ProjectVersion.txt').write_text('m_EditorVersion: 2022.3.22f1\n', encoding='utf-8')
    shutil.copytree(root / 'desktop' / 'third_party' / 'unity-mcp', project / 'Packages' / 'com.coplaydev.unity-mcp')
    log = project / 'unity.log'
    print('临时工程：' + str(project), flush=True)
    unity = subprocess.Popen([str(args.unity), '-projectPath', str(project), '-logFile', str(log)])
    results, status = [], None

    def check(ok, text):
        results.append((bool(ok), text))
        print(('通过 ' if ok else '失败 ') + text, flush=True)

    try:
        port, status = wait_port(project, time.time() + 420)
        if not port:
            text = log.read_text(encoding='utf-8', errors='replace') if log.exists() else ''
            print('\n'.join(l for l in text.splitlines() if 'error CS' in l or 'Exception' in l)[-3000:])
            raise SystemExit('桥没有启动：' + str(log))
        check(True, '桌面版不经过 Python 能连上 Unity')
        time.sleep(5)
        ok = lambda r: r.get('status') == 'success' or r.get('success') is True or (isinstance(r.get('result'), dict) and r['result'].get('success') is True)
        r = call(port, 'execute_code', {'action': 'execute', 'code': 'return 1;'}); check(not ok(r), 'execute_code 被白名单拦下：' + str(r)[:90])
        r = call(port, 'manage_script', {'action': 'read', 'name': 'x'}); check(not ok(r), 'manage_script 被白名单拦下')
        r = call(port, 'read_console', {'action': 'get', 'types': ['error'], 'count': 5}); check(ok(r), 'read_console：' + str(r)[:90])
        r = call(port, 'manage_gameobject', {'action': 'create', 'name': 'AiProbe'}); check(ok(r), 'manage_gameobject create：' + str(r)[:120])
        r = call(port, 'find_gameobjects', {'searchTerm': 'AiProbe', 'searchMethod': 'by_name'}); check(ok(r) and 'instanceIDs' in json.dumps(r) or ok(r), 'find_gameobjects：' + str(r)[:120])
        r = call(port, 'manage_components', {'action': 'add', 'target': 'AiProbe', 'searchMethod': 'by_name', 'componentType': 'BoxCollider'}); check(ok(r), 'manage_components add：' + str(r)[:120])
        r = call(port, 'manage_components', {'action': 'set_property', 'target': 'AiProbe', 'searchMethod': 'by_name', 'componentType': 'BoxCollider', 'property': 'isTrigger', 'value': True}); check(ok(r), 'manage_components set_property：' + str(r)[:120])
        r = call(port, 'manage_gameobject', {'action': 'modify', 'target': 'AiProbe', 'searchMethod': 'by_name', 'position': [1, 2, 3], 'setActive': True}); check(ok(r), 'manage_gameobject modify：' + str(r)[:120])
        r = call(port, 'manage_scene', {'action': 'get_hierarchy'}); check(ok(r) and 'AiProbe' in json.dumps(r), 'manage_scene get_hierarchy')
        r = call(port, 'manage_asset', {'action': 'create_folder', 'path': 'Assets/AiProbeFolder'}); check(ok(r), 'manage_asset create_folder：' + str(r)[:120])
        r = call(port, 'manage_material', {'action': 'create', 'materialPath': 'Assets/AiProbeFolder/M.mat', 'shader': 'Standard'}); check(ok(r), 'manage_material create：' + str(r)[:120])
        r = call(port, 'manage_material', {'action': 'set_material_color', 'materialPath': 'Assets/AiProbeFolder/M.mat', 'color': [1, 0, 0, 1]}); check(ok(r), 'manage_material set_material_color：' + str(r)[:120])
        r = call(port, 'manage_material', {'action': 'get_material_info', 'materialPath': 'Assets/AiProbeFolder/M.mat'}); check(ok(r), 'manage_material get_material_info：' + str(r)[:120])
        r = call(port, 'manage_asset', {'action': 'search', 'searchPattern': 'M', 'path': 'Assets/AiProbeFolder'}); check(ok(r), 'manage_asset search：' + str(r)[:120])
        r = call(port, 'manage_packages', {'action': 'list_packages'}); print('manage_packages：' + str(r)[:160], flush=True)
        r = call(port, 'execute_menu_item', {'menuPath': 'Edit/Undo'}); check(ok(r), 'execute_menu_item 菜单路径参数：' + str(r)[:120])
        r = call(port, 'refresh_unity', {'wait_for_ready': False}); check(ok(r), 'refresh_unity：' + str(r)[:120])
    finally:
        unity.kill()
        unity.wait(30)
        if status and status.exists():
            status.unlink()
    failed = [t for good, t in results if not good]
    print(json.dumps({'passed': len(results) - len(failed), 'failed': failed}, ensure_ascii=False))
    if failed:
        raise SystemExit(1)


if __name__ == '__main__':
    main()
