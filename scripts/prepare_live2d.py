"""Prepare the authorized fixed companion; original archive is never modified."""
import argparse
import hashlib
import io
import json
from pathlib import Path
import zipfile

from PIL import Image

ROOT = Path(__file__).resolve().parents[1]


def prepare(archive):
    dest = ROOT / 'native/static/live2d/deepseek-v1'
    dest.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(archive) as z:
        model_path, = [n for n in z.namelist() if n.endswith('.model3.json')]
        folder = model_path.rsplit('/', 1)[0] + '/'
        model = json.loads(z.read(model_path))
        refs = model['FileReferences']
        for key, name in [('Moc', 'model.moc3'), ('Physics', 'physics.json')]:
            (dest / name).write_bytes(z.read(folder + refs[key]))
            refs[key] = name
        refs.pop('DisplayInfo', None)
        for i, name in enumerate(refs['Textures']):
            with Image.open(io.BytesIO(z.read(folder + name))) as image:
                image.thumbnail((2048, 2048), Image.Resampling.LANCZOS)
                output = f'texture-{i}.png'
                image.save(dest / output, optimize=True)
                refs['Textures'][i] = output
        refs['Expressions'] = []
        refs['Motions'] = {'Idle': [], 'Actions': []}
        for name in sorted(z.namelist()):
            if not name.startswith(folder):
                continue
            if name.endswith('.exp3.json'):
                label = name.rsplit('/', 1)[1].removesuffix('.exp3.json')
                output = f'expression-{len(refs["Expressions"])}.json'
                (dest / output).write_bytes(z.read(name))
                refs['Expressions'].append({'Name': label, 'File': output})
            elif name.endswith('.motion3.json'):
                label = name.rsplit('/', 1)[1].removesuffix('.motion3.json')
                group = 'Idle' if label == 'IDLE' else 'Actions'
                output = f'motion-{group.lower()}-{len(refs["Motions"][group])}.json'
                (dest / output).write_bytes(z.read(name))
                refs['Motions'][group].append({'Name': label, 'File': output})
        (dest / 'model.model3.json').write_text(json.dumps(model, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
        notice, = [n for n in z.namelist() if n.endswith('Live2D 模型使用须知.txt')]
        (dest / 'MODEL-NOTICE.txt').write_bytes(z.read(notice))
    print('Prepared', dest)
    print('Source SHA-256:', hashlib.sha256(Path(archive).read_bytes()).hexdigest())
    print('Runtime assets:', sum(p.stat().st_size for p in dest.iterdir()), 'bytes')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('archive', type=Path)
    prepare(parser.parse_args().archive)
