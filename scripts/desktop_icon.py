"""桌面版的程序图标：和飞牛应用图标同一张（build_fpk.icon_png），写成 Windows 资源文件 desktop/rsrc_windows_amd64.syso。
go build 会自动把同目录的 .syso 链接进 exe：资源管理器、任务栏里显示这个图标，Wails 也从资源 ID 3 读窗口左上角的图标。
build-desktop.ps1 每次编译前运行；生成的 .syso 不入库。

.syso 是只有一个 .rsrc 节的 COFF 目标文件：资源目录树（类型 → ID → 语言 → 数据项）+ 图标数据，
数据项里的地址要靠重定位（IMAGE_REL_AMD64_ADDR32NB）在链接时填成 RVA。"""
from __future__ import annotations

import struct
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from build_fpk import ROOT, icon_png  # noqa: E402

SIZES = (16, 20, 24, 32, 40, 48, 64, 128, 256)
RT_ICON, RT_GROUP_ICON = 3, 14
GROUP_ID = 3  # Wails 读窗口图标用的资源 ID（winc.AppIconID）
LANG = 0x0409


def align(n: int, a: int = 8) -> int:
    return (n + a - 1) // a * a


def build_rsrc(icons: list[bytes]) -> tuple[bytes, list[int]]:
    """返回 .rsrc 节的内容和需要重定位的位置（数据项的 OffsetToData 字段）。"""
    group = struct.pack('<HHH', 0, 1, len(icons))
    for i, (size, data) in enumerate(zip(SIZES, icons), start=1):
        dim = 0 if size >= 256 else size
        group += struct.pack('<BBBBHHIH', dim, dim, 0, 0, 1, 32, len(data), i)
    # 资源：(类型, ID, 数据)，类型、ID 都按从小到大
    resources = [(RT_ICON, i, data) for i, data in enumerate(icons, start=1)] + [(RT_GROUP_ICON, GROUP_ID, group)]
    types = sorted({t for t, _, _ in resources})

    def directory(count: int) -> bytes:
        return struct.pack('<IIHHHH', 0, 0, 0, 0, 0, count)

    # 先算各部分的位置：根目录、各类型目录、各 ID 目录（每个下面一个语言）、数据项、数据
    pos = 16 + 8 * len(types)
    type_dir = {}
    for t in types:
        type_dir[t] = pos
        pos += 16 + 8 * sum(1 for rt, _, _ in resources if rt == t)
    id_dir = {}
    for t, rid, _ in resources:
        id_dir[(t, rid)] = pos
        pos += 16 + 8
    entry = {}
    for t, rid, _ in resources:
        entry[(t, rid)] = pos
        pos += 16
    data_at = {}
    for t, rid, data in resources:
        pos = align(pos)
        data_at[(t, rid)] = pos
        pos += len(data)

    out = bytearray(align(pos))
    relocs = []
    sub = 0x80000000
    out[0:16] = directory(len(types))
    for i, t in enumerate(types):
        out[16 + 8 * i:24 + 8 * i] = struct.pack('<II', t, sub | type_dir[t])
    for t in types:
        ids = [(rid) for rt, rid, _ in resources if rt == t]
        base = type_dir[t]
        out[base:base + 16] = directory(len(ids))
        for i, rid in enumerate(ids):
            out[base + 16 + 8 * i:base + 24 + 8 * i] = struct.pack('<II', rid, sub | id_dir[(t, rid)])
    for t, rid, data in resources:
        base = id_dir[(t, rid)]
        out[base:base + 16] = directory(1)
        out[base + 16:base + 24] = struct.pack('<II', LANG, entry[(t, rid)])
        e = entry[(t, rid)]
        out[e:e + 16] = struct.pack('<IIII', data_at[(t, rid)], len(data), 0, 0)
        relocs.append(e)
        d = data_at[(t, rid)]
        out[d:d + len(data)] = data
    return bytes(out), relocs


def coff(section: bytes, relocs: list[int]) -> bytes:
    header_size, section_header_size = 20, 40
    raw_at = header_size + section_header_size
    reloc_at = raw_at + len(section)
    symtab_at = reloc_at + 10 * len(relocs)
    head = struct.pack('<HHIIIHH', 0x8664, 1, 0, symtab_at, 1, 0, 0)
    sect = struct.pack('<8sIIIIIIHHI', b'.rsrc', 0, 0, len(section), raw_at, reloc_at, 0, len(relocs), 0, 0x40000040)
    rel = b''.join(struct.pack('<IIH', r, 0, 3) for r in relocs)  # 3 = IMAGE_REL_AMD64_ADDR32NB，符号 0 = .rsrc 节
    sym = struct.pack('<8sIhHBB', b'.rsrc', 0, 1, 0, 3, 0)  # 存储类 3 = STATIC
    strings = struct.pack('<I', 4)
    return head + sect + section + rel + sym + strings


def main():
    icons = [icon_png(size) for size in SIZES]
    section, relocs = build_rsrc(icons)
    target = ROOT / 'desktop' / 'rsrc_windows_amd64.syso'
    target.write_bytes(coff(section, relocs))
    print(f'已生成 {target}（{len(SIZES)} 种尺寸）')


if __name__ == '__main__':
    main()
