#!/usr/bin/env python3
"""
自动更新 README.md 的构建统计（CI 在 build_releases.py 之后运行）。

数据来源（口径：文件真值优先）:
  1. 解析 msp_*.dat —— README 承诺的是「下载回来的文件里有多少条」
  2. build_summary.json 只在没有任何 DAT 可解析时兜底（它是构建器自述，可能漂移）
  3. 有 DAT 但解析结果不可信（抛错 / 结构告警 / 有坏记录）时**直接失败**，
     既不用 0 条覆盖，也不拿摘要顶替

更新内容:
  * <!-- STATS:START --> ... <!-- STATS:END --> 之间的三档主表（win10 兼容副本另作备注）
  * <!-- TAGLINE:START --> ... <!-- TAGLINE:END --> 之间的宣传语词条数
  * 顶部徽章里的「万条」数字
  * <!-- BUILD_DATE: YYYY-MM-DD -->
"""

import json
import os
import re
import sys
from datetime import date
from pathlib import Path

ROOT = Path(__file__).parent.parent
sys.path.insert(0, str(ROOT))

from src.parser import MSPinyinParser  # noqa: E402


class StatsError(RuntimeError):
    """发布产物的词条数不可信（文件损坏、解析失败或与摘要说不清）。"""



STATS_START = '<!-- STATS:START -->'
STATS_END = '<!-- STATS:END -->'
TAGLINE_START = '<!-- TAGLINE:START -->'
TAGLINE_END = '<!-- TAGLINE:END -->'

SCENES = {
    'msp_lite.dat': '核心主力档，旧版设置页可用（≤20 万条）',
    'msp_standard.dat': '扩充档，含单字，适合新版 App',
    'msp_full.dat': '全量归档，仅供存档 / 转其他输入法',
    # 只能用于表下备注（句子以「是」开头，塞进表格列里语义会断）
    'msp_win10.dat': '是 `msp_lite.dat` 的字节副本，仅为兼容旧下载链接',
}

# 兼容副本与 lite 分化时的文案：说明差异，而不是继续声称「完全一致」
SCENES_DIVERGED = {
    'msp_win10.dat': '与 `msp_lite.dat` 不一致，见构建日志；表内按各自文件如实展示',
}


def format_size(size_bytes: int) -> str:
    if size_bytes < 1024:
        return f"{size_bytes} B"
    if size_bytes < 1024 * 1024:
        return f"{size_bytes / 1024:.0f} KB"
    return f"~{size_bytes / (1024 * 1024):.0f} MB"


DAT_FILES = ['msp_lite.dat', 'msp_standard.dat', 'msp_full.dat', 'msp_win10.dat']
MAIN_TIERS = DAT_FILES[:3]


def _search_dirs(root: Path):
    """发布产物可能落在仓库根（CI）或 .tmp/dist/（本地构建）。"""
    return [root, root / '.tmp' / 'dist']


def _load_summary_stats(root: Path):
    """读 build_summary.json 的自述统计，返回 (stats, 来源路径)。

    两个位置都可能有摘要（根 = CI，`.tmp/dist/` = 本地构建），同样按 mtime 取最新；
    它是构建器的自述计数，只在没有 DAT 可解析时兜底。
    """
    candidates = [path for path in (root / 'build_summary.json',
                                    root / '.tmp' / 'dist' / 'build_summary.json')
                  if path.is_file()]
    for candidate in sorted(candidates, key=lambda path: path.stat().st_mtime, reverse=True):
        try:
            summary = json.loads(candidate.read_text(encoding='utf-8'))
        except (OSError, json.JSONDecodeError) as exc:
            print(f"  Warning: 摘要不可读，忽略 {candidate}: {exc}")
            continue
        stats = {}
        for item in summary.get('profiles', []):
            stats[item['file']] = {'count': item['entries'], 'size': item['size_bytes']}
        if stats:
            return stats, candidate
    return {}, None


def _parse_dat(path: Path):
    """回读 DAT，返回 (条数, 问题)。问题非空说明这份文件的条数不可信。"""
    parser = MSPinyinParser()
    try:
        count = parser.load(str(path))
    except Exception as exc:
        return None, f"解析失败: {exc}"
    warnings = list(getattr(parser, 'warnings', []) or [])
    invalid = getattr(parser, 'invalid_entries', 0) or 0
    if invalid:
        return None, f"有 {invalid} 条记录无法解析"
    if warnings:
        return None, f"结构告警: {warnings[0]}"
    return count, None


def _pick_dat(root: Path, filename: str):
    """同名产物可能同时存在于根与 .tmp/dist/，按修改时间从新到旧排列。"""
    candidates = [d / filename for d in _search_dirs(root) if (d / filename).is_file()]
    return sorted(candidates, key=lambda path: path.stat().st_mtime, reverse=True)


def _load_dat_stats(root: Path) -> dict:
    """解析发布文件，返回 {文件名: {'count', 'size', 'source'}}。

    最新那份不可信就直接抛 StatsError —— 退回旧副本会把「上一批的数字」当作本次
    发布结果，等于用沉默掩盖一次构建失败。
    """
    stats = {}
    for filename in DAT_FILES:
        candidates = _pick_dat(root, filename)
        if not candidates:
            continue
        newest = candidates[0]
        count, problem = _parse_dat(newest)
        if problem is not None:
            raise StatsError(f"{filename} 最新产物不可信（{newest}）：{problem}")
        for older in candidates[1:]:
            other_count, other_problem = _parse_dat(older)
            if other_problem is not None:
                print(f"  Warning: 忽略损坏的旧副本 {older}: {other_problem}")
            elif other_count != count:
                print(f"  Warning: {filename} 存在多份产物且条数不同"
                      f"（{newest} = {count:,} 条，{older} = {other_count:,} 条），取最新那份")
        stats[filename] = {'count': count,
                           'size': os.path.getsize(newest),
                           'source': newest}
    return stats


def load_stats(root: Path) -> dict:
    """返回 {文件名: {'count': int, 'size': int}}。

    口径：**文件解析优先，摘要只做兜底**。README 对外承诺的是「下载回来的文件里
    有多少条」，而 build_summary.json 里的 entries 是构建器的自述计数；两者一旦
    漂移，摘要优先就会把错误的数字发布出去。

    解析不可信（抛错 / 结构告警 / 有坏记录）时抛 StatsError，调用方必须失败退出：
    写一个 0 条或旧批次的数字进 README，比不更新更糟。
    """
    from_files = _load_dat_stats(root)
    from_summary, summary_path = _load_summary_stats(root)

    adaptive = {name: value for name, value in from_summary.items()
                if name not in from_files}
    for filename, item in from_files.items():
        claimed = from_summary.get(filename)
        same_batch = summary_path is not None and summary_path.parent == item['source'].parent
        if claimed and same_batch and claimed.get('count') != item.get('count'):
            print(f"  Warning: {filename} 摘要自述 {claimed.get('count')} 条，"
                  f"文件实际 {item.get('count')} 条 —— 以文件为准")
    if from_files and adaptive:
        print(f"  Warning: 以下产物没有 DAT 可解析，退回摘要自述: "
              f"{', '.join(sorted(adaptive))}")

    if from_files.get('msp_win10.dat') and from_files.get('msp_lite.dat'):
        lite, win10 = from_files['msp_lite.dat'], from_files['msp_win10.dat']
        if lite['count'] != win10['count'] or lite['size'] != win10['size']:
            print(f"  Warning: msp_win10.dat 与 msp_lite.dat 不一致"
                  f"（{win10['count']:,} 条 / {win10['size']} B vs "
                  f"{lite['count']:,} 条 / {lite['size']} B），按各自文件如实展示")

    stats = {name: {'count': value['count'], 'size': value['size']}
             for name, value in from_files.items()}
    stats = {**adaptive, **stats}
    if 'msp_win10.dat' not in stats:
        print("  Warning: 没有 msp_win10.dat 可解析，README 不写兼容副本备注")
    return stats


def render_stats_block(stats: dict) -> str:
    """三档主表 + 兼容副本备注（`msp_win10.dat` 不进主表，避免被当成第四档）。

    没有任何档位数据时返回空串：宁可不写，也不发出只有表头的空表。
    """
    if not any(stats.get(name) for name in MAIN_TIERS):
        return ''
    lines = [
        STATS_START,
        '| 文件 | 词条数 | 大小 | 适用场景 |',
        '|:---|---:|---:|:---|',
    ]
    for filename in MAIN_TIERS:
        item = stats.get(filename)
        if not item:
            continue
        count = f"{item['count']:,}" if item.get('count') is not None else 'N/A'
        name = f'**{filename}**' if filename == 'msp_lite.dat' else filename
        lines.append(f'| {name} | {count} | {format_size(item["size"])} | {SCENES[filename]} |')

    win10 = stats.get('msp_win10.dat')
    lite = stats.get('msp_lite.dat')
    if win10:
        count = f"{win10['count']:,}" if win10.get('count') is not None else 'N/A'
        diverged = bool(lite) and (lite['count'] != win10['count']
                                   or lite['size'] != win10['size'])
        scene = SCENES_DIVERGED['msp_win10.dat'] if diverged else SCENES['msp_win10.dat']
        lines.append('')
        lines.append(f'> `msp_win10.dat`（{count} 条，{format_size(win10["size"])}）{scene}。')
    lines.append(STATS_END)
    return '\n'.join(lines)


def render_tagline_block(wan: int) -> str:
    """生成居中头部的宣传语区块。"""
    return '\n'.join([
        TAGLINE_START,
        f'<p><strong>{wan}万+</strong> 条有效词条 · 三档可选 · 每月自动更新</p>',
        TAGLINE_END,
    ])


def update_readme(readme_path: Path, stats: dict) -> bool:
    if not readme_path.exists():
        print(f'ERROR: README.md 不存在: {readme_path}')
        return False

    content = readme_path.read_text(encoding='utf-8')
    original = content

    if STATS_START in content and STATS_END in content:
        start = content.index(STATS_START)
        end = content.index(STATS_END) + len(STATS_END)
        content = content[:start] + render_stats_block(stats) + content[end:]

    full_count = stats.get('msp_full.dat', {}).get('count')
    if full_count:
        wan = full_count // 10000
        if TAGLINE_START in content and TAGLINE_END in content:
            start = content.index(TAGLINE_START)
            end = content.index(TAGLINE_END) + len(TAGLINE_END)
            content = content[:start] + render_tagline_block(wan) + content[end:]
        content = re.sub(
            r'\[!\[词条数\]\([^)]*\)\]\([^)]*\)',
            f'[![词条数](https://img.shields.io/badge/词条-{wan}万+-blue)]'
            f'(https://github.com/arbaleast/msp-dict/releases)',
            content,
        )

    content = re.sub(
        r'<!--\s*BUILD_DATE:\s*\d{4}-\d{2}-\d{2}\s*-->',
        f'<!-- BUILD_DATE: {date.today().isoformat()} -->',
        content,
    )

    if content != original:
        readme_path.write_text(content, encoding='utf-8')
        return True
    return False


def main() -> int:
    print('=== README 统计更新工具 ===\n')
    try:
        stats = load_stats(ROOT)
    except StatsError as exc:
        print(f'ERROR: {exc}', file=sys.stderr)
        print('未写入 README（宁可不更新，也不发布不可信的词条数）', file=sys.stderr)
        return 1
    if not stats:
        print('未找到任何 msp_*.dat 或 build_summary.json，跳过')
        return 1
    for filename, item in stats.items():
        count = f"{item['count']:,}" if item.get('count') is not None else 'N/A'
        print(f"  {filename}: {count} 条, {format_size(item['size'])}")

    updated = update_readme(ROOT / 'README.md', stats)
    print('\n✅ README.md 已更新' if updated else '\nℹ️  README.md 无需更新')
    return 0


if __name__ == '__main__':
    sys.exit(main())
