"""生成模仿 NAS「VRChat Resource Library」结构的本地测试资源库（图片为程序生成的色块）。"""
import colorsys, os, random, subprocess, sys
from pathlib import Path
from PIL import Image, ImageDraw

root = Path(sys.argv[1])
random.seed(7)

def image(path, w=900, h=900, fmt=None):
    path.parent.mkdir(parents=True, exist_ok=True)
    hue = random.random()
    top = tuple(int(c * 255) for c in colorsys.hsv_to_rgb(hue, .35, .97))
    bottom = tuple(int(c * 255) for c in colorsys.hsv_to_rgb((hue + .12) % 1, .55, .75))
    img = Image.new('RGB', (w, h))
    d = ImageDraw.Draw(img)
    for y in range(h):
        t = y / h
        d.line([(0, y), (w, y)], fill=tuple(int(a + (b - a) * t) for a, b in zip(top, bottom)))
    cx, cy = w // 2, int(h * .55)
    r = min(w, h) // 4
    d.ellipse([cx - r, cy - r, cx + r, cy + r], fill=(255, 255, 255))
    d.ellipse([cx - r // 2, cy - r - r // 2, cx + r // 2, cy - r // 2], fill=(255, 255, 255))
    d.rectangle([0, h - h // 7, w, h], fill=(20, 28, 36))
    img.save(path, fmt)

def blob(path, size):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(b'')
    if os.name == 'nt':  # 稀疏文件：显示真实体积但不占磁盘
        subprocess.run(['fsutil', 'sparse', 'setflag', str(path)], check=True, capture_output=True)
    with open(path, 'r+b') as f:
        f.truncate(size)

MB = 1024 * 1024
pairs = {
    '': [('【46アバター対応】なでなでEx（Last Update 27 06 25）', 'webp', 'zip', 2), ('6904663 - Noir Temptation - Fullset', 'jpg', 'zip', 881), ('RBS_Tokyo004-v1.0.1_20250511', 'webp', 'zip', 290)],
    '单模型适配 Single/Airi': [('Airi_-_Face_Tracking_Add-on', 'jpg', 'zip', 4), ('Pla4yg1rl_Airi', 'jpg', 'zip', 353)],
    '单模型适配 Single/Airi/衣服 Clothes': [('_くらくら__COZY_WEAR_Airi', 'jpg', 'zip', 5), ('『 Sweet Moment ☕️ 』 (愛莉 Airi)', 'jpg', 'zip', 410), ('🐇Neol Bunny Remake🐇10アバター対応 [ AIRI ONLY ]', 'jpg', 'rar', 342)],
    '单模型适配 Single/Shinano/衣服 Clothes': [(f'Shinano Outfit {i:02d}', random.choice(['png', 'jpg']), random.choice(['zip', 'zip', '7z', 'rar']), random.randint(3, 600)) for i in range(1, 31)],
    '单模型适配 Single/Shinano/发型 Hair': [(f'Hair Style {c}', 'png', 'unitypackage', random.randint(1, 40)) for c in 'ABCDEFG'],
    '饰品 Accessories': [(f'Ribbon Set {i}', 'webp', 'zip', random.randint(1, 30)) for i in range(1, 13)] + [('NoPreview Earrings', None, 'unitypackage', 2)],
    '模型插件 AvatarPlugins': [('5200038 komino_ToeMotion - Realistic Toe collision for Vrchat_ToeMotion', 'jpg', 'zip', 2), ('GestureManager_booth_4321987', 'png', 'unitypackage', 1)],
    '姿势 Pose': [(f'Pose Pack Vol.{i}', 'png', 'zip', random.randint(1, 20)) for i in range(1, 7)],
}
for folder, entries in pairs.items():
    for stem, img_ext, arc_ext, size in entries:
        base = root / folder
        if img_ext:
            w, h = random.choice([(900, 900), (1200, 900), (900, 1200), (1600, 900)])
            image(base / f'{stem}.{img_ext}', w, h)
        blob(base / f'{stem}.{arc_ext}', size * MB)

folders = {
    '单模型适配 Single/Airi/衣服 Clothes/6100890 【愛莉用】🌏Gravity🌏': (['6100890 【愛莉用】🌏Gravity🌏.png'], ['Airi_Gravity_Ver1.00.zip', 'Gravity_Material_Pack_Ver1.01.zip', 'Gravity_PSD_Ver1.00.zip']),
    '单模型适配 Single/Airi/衣服 Clothes/Airi_Sweats_v.1.00': (['Airi_Sweats_v.1.00.jpg'], ['Airi_Sweats_v.1.00.zip', 'Sweats_Materialpack_v.1.00.zip']),
    '未整理/【7アバター対応】FlowerHairpin': (['Booth-7819894-01.png', 'Booth-7819894-02.png', 'Booth-7819894-03.png'], ['FlowerHairpin_v1.zip', 'FlowerHairpin_Texture.7z']),
    '未整理/Tenshi to Akuma': (['Tenshi to Akuma.png'], ['Tenshi to Akuma.zip']),
}
for folder, (images, archives) in folders.items():
    for i, name in enumerate(images):
        image(root / folder / name, 2400 if i == 0 else 1200, 2400 if i == 0 else 900)
    for name in archives:
        blob(root / folder / name, random.randint(2, 200) * MB)
# 与 RipperStore 插件相同格式的下载说明：密码、BOOTH 链接，末尾附商品介绍。
(root / '未整理/【7アバター対応】FlowerHairpin/下载说明.txt').write_bytes((
    '【7アバター対応】FlowerHairpin\r\n\r\n正文密码（也可能是压缩包密码）：\r\nFlowerpin\r\n\r\nBOOTH：\r\nhttps://booth.pm/ja/items/7819894\r\n\r\n'
    '压缩包不会自动解压或执行。\r\n' + '-' * 40 + '\r\n商品介绍（https://booth.pm/en/items/7819894）：\r\n'
    '春の花をモチーフにしたヘアピンです。\r\n7体のアバターに対応しています。\r\n\r\n【対応アバター】\r\n愛莉 / しなの / マヌカ / 桔梗 / ラスク / ソラハ / 竜胆\r\n\r\n'
    '【導入方法】\r\n1. Modular Avatar をインポート\r\n2. unitypackage をインポート\r\n3. Prefab をアバターにドラッグ\r\n\r\n'
    '【利用規約】\r\nVN3ライセンス https://www.vn3.org/ を参照してください。\r\n').encode('utf-8'))
(root / '未整理/Tenshi to Akuma/Tenshi to Akuma-下载说明.txt').write_text('BOOTH：https://booth.pm/ja/items/5555123\n', encoding='utf-8')
for i in range(1, 9):
    image(root / 'Matcap' / f'matcap_{i:02d}.png', 512, 512)
print('fixture ready:', root)

# 多模型衣服：真正的 ZIP，内部按模型分 unitypackage / 文件夹，用于测试适配识别。
import zipfile


def outfit_zip(path, entries):
    path.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(path, 'w') as z:
        for name in entries:
            z.writestr(name, b'' if name.endswith('/') else b'x')


for avatar in ['Manuka', 'Kikyo', 'Rusk', 'Kuuta']:
    image(root / '单模型适配 Single' / avatar / f'{avatar} base.png', 900, 900)
    blob(root / '单模型适配 Single' / avatar / f'{avatar} base.zip', 120 * MB)

fullset = root / '多模型适配衣服 FullSet'
image(fullset / '可爱风格/Happy Pop Lollipop/Happy Pop Lollipop.png', 1200, 1200)
outfit_zip(fullset / '可爱风格/Happy Pop Lollipop/HappyPop_v1.0.zip',
           [f'HappyPop/HappyPop_{a}.unitypackage' for a in ['Airi', 'Shinano', 'Manuka', 'Kikyo', 'Foxy']] + ['HappyPop/Textures/Lime_color.png', 'HappyPop/README.txt'])
image(fullset / '睡衣/【5アバター対応】Night Wear.jpg', 1000, 1000)
outfit_zip(fullset / '睡衣/【5アバター対応】Night Wear.zip',
           ['NightWear/', 'NightWear/Airi/', 'NightWear/Airi/NightWear.prefab', 'NightWear/Rusk/', 'NightWear/Foxy/', 'NightWear/Common/'])
image(fullset / '睡衣/Pajama Set.jpg', 1000, 1000)
outfit_zip(fullset / '睡衣/Pajama Set.zip', ['Pajama/Pajama_シナノ.unitypackage', 'Pajama/Pajama_マヌカ.unitypackage', 'Pajama/Pajama_Foxy.unitypackage'])
image(fullset / '朋克/8240035 MintPunk v1.0.png', 1000, 1000)
outfit_zip(fullset / '朋克/8240035 MintPunk v1.0.zip', ['MintPunk/MintPunk_AllAvatars.unitypackage'])
print('outfits ready')

# 没有预览图、只有压缩包和带 Booth 链接的说明（测试从 BOOTH 补图）
touch_dir = root / '单模型适配 Single/Airi/动画 Animation/「ToeMotion」 Touch Test'
blob(touch_dir / 'ToeMotion_v2.rar', 1 * MB)
(touch_dir / '下载说明.txt').write_text('ToeMotion\r\n\r\nBOOTH：\r\nhttps://booth.pm/ja/items/5200038\r\n', encoding='utf-8')
for old in touch_dir.glob('ToeMotion_v2.*'):
    if old.suffix != '.rar':
        old.unlink()
print('no-cover item ready')

# 解压开的商品文件夹（Kipfel 发型）：里面的贴图不应成为一张张「仅图片」
kp = root / '单模型适配 Single/Kipfel/衣服 Clothes/4897805 Fluffy long hair/MofuMofuLong/MofuMofuLong'
for name in ['weil', 'wolferia', 'shinra', 'maki', 'kuronatsu', 'maya']:
    image(kp / 'Texture/PNG' / f'{name}.png', 512, 512)
image(kp / 'Texture/UV/hair_UV.png', 512, 512)
image(kp / 'Texture/MASK/AlphaMask.png', 256, 256)
for name in ['FBX/MofuMofuLong.fbx', 'Prefab/MofuMofuLong_Kipfel.prefab', 'Prefab/MofuMofuLong_Kipfel.prefab.meta']:
    (kp / name).parent.mkdir(parents=True, exist_ok=True)
    (kp / name).write_bytes(b'x')
image(root / '单模型适配 Single/Kipfel/Kipfel base.png', 900, 900)
blob(root / '单模型适配 Single/Kipfel/Kipfel base.zip', 80 * MB)
# 单独出售的眼睛贴图包（有下载说明）
ep = root / '贴图(多模型适配) Texture/Lovable Eye Texture'
for avatar in ['Airi', 'Shinano', 'Manuka']:
    image(ep / f'For_{avatar}' / f'eye_{avatar}.png', 512, 512)
(ep / '下载说明.txt').write_text('Lovable Eye Texture\r\n\r\nBOOTH：\r\n未提供\r\n', encoding='utf-8')
print('extracted fixtures ready')
