#!/usr/bin/env python3
"""生成 Release 正文：以「本次更新了什么」为主，安装/数据来源等长文留在 README。

为什么不用 build_summary.json：摘要里的 `entries` 是构建器的自述计数，一旦写盘
阶段发生丢条/多条，摘要与文件就会漂移，把错误数字发布到 Release 页。这里回读
`msp_*.dat`，用文件里真实存在的词条数生成表格。

用法:
    python scripts/gen_release_notes.py --tag v2026.12.01 --dat-dir . \
        --previous-body prev_body.md --changelog CHANGELOG.md \
        --template docs/release-notes-template.md --output release_notes.md
"""

import argparse
import re
import sys
from pathlib import Path

ROOT = Path(__file__).parent.parent
sys.path.insert(0, str(ROOT))

from src.format_spec import HEADER_SIZE, HEADER_VERSION, MAGIC  # noqa: E402
from src.parser import MSPinyinParser  # noqa: E402

FILES = ('msp_lite.dat', 'msp_standard.dat', 'msp_full.dat', 'msp_win10.dat')

LABELS = {
    'msp_lite.dat': '**核心主力档**：日常使用首选',
    'msp_standard.dat': '全能进阶档：覆盖更广',
    'msp_full.dat': '全量档：仅供存档 / 转 Rime 等其他输入法',
    'msp_win10.dat': '兼容旧链接（= `msp_lite.dat`）',
}

# 正文溯源标记：只有带这个标记的正文，条数才是「回读 DAT」得到的
PROVENANCE = '<!-- entries: dat-parse -->'

# 「上版正文表格 → 条数」：兼容 `| msp_lite.dat | 199,580 |` 与带粗体的写法
PREV_ROW = re.compile(r'^\|\s*\*{0,2}(msp_\w+\.dat)\*{0,2}\s*\|\s*([\d,]+)\s*\|')
STAT_ROW = re.compile(r'^\|\s*([^|]+?)\s*\|\s*([\d,]+)\s*\|')


def format_size(size_bytes: int) -> str:
    size_mb = size_bytes / 1024 / 1024
    if size_mb >= 1:
        return f'{size_mb:.0f} MB'
    return f'{size_bytes / 1024:.0f} KB'


def dat_entry_count(path: Path) -> int:
    """回读 DAT，返回文件里真实存在的词条数；不可信时抛 ValueError。"""
    parser = MSPinyinParser()
    try:
        count = parser.load(str(path))
    except Exception as exc:
        raise ValueError(f"{path.name} 解析失败: {exc}") from exc
    invalid = getattr(parser, 'invalid_entries', 0) or 0
    warnings = list(getattr(parser, 'warnings', []) or [])
    if invalid:
        raise ValueError(f"{path.name} 有 {invalid} 条记录无法解析")
    if warnings:
        raise ValueError(f"{path.name} 结构告警: {warnings[0]}")
    return count


def parse_previous_counts(text: str):
    """从上一版 Release 正文取各档条数，返回 (counts, trusted)。

    旧管线的正文里那一列是 build_summary.json 的自述数字（可能与文件差十几到几百
    条）；拿它当基线，会把「口径切换」发布成一次数据变更。因此只有带
    PROVENANCE 标记的正文才参与对比。
    """
    counts = {}
    for line in text.splitlines():
        match = PREV_ROW.match(line.strip())
        if match:
            counts[match.group(1)] = int(match.group(2).replace(',', ''))
    return counts, PROVENANCE in text


def collect_counts(dat_dir: Path) -> dict:
    missing = [name for name in FILES if not (dat_dir / name).is_file()]
    if missing:
        raise FileNotFoundError(f"发布产物缺失: {', '.join(missing)}（目录: {dat_dir}）")
    return {name: dat_entry_count(dat_dir / name) for name in FILES}


def format_delta(current: int, previous) -> str:
    if previous is None:
        return '—'
    diff = current - previous
    if diff == 0:
        return '±0'
    return f'{diff:+,}'


def render_table(dat_dir: Path, counts: dict, previous: dict, compare: bool = True) -> str:
    rows = []
    for name in FILES:
        path = dat_dir / name
        display = f'**{name}**' if name == 'msp_lite.dat' else name
        middle = f' | {format_delta(counts[name], previous.get(name))}' if compare else ''
        rows.append(f'| {display} | {counts[name]:,}{middle} | '
                    f'{format_size(path.stat().st_size)} | {LABELS[name]} |')
    return '\n'.join(rows)


def _changelog_stats(changelog_path: Path) -> dict:
    """从 merge 生成的 CHANGELOG 里取「词库统计」表的关键数字。"""
    if not changelog_path.is_file():
        return {}
    wanted = {'去重后总词条': 'total', '可写入 DAT（有拼音）': 'writable',
              '可写入 DAT': 'writable'}
    stats = {}
    for line in changelog_path.read_text(encoding='utf-8').splitlines():
        match = STAT_ROW.match(line.strip())
        if not match:
            continue
        key = wanted.get(match.group(1).strip())
        if key and key not in stats:
            stats[key] = int(match.group(2).replace(',', ''))
    return stats


def render_changes(counts: dict, baseline: dict, previous_tag, changelog_path: Path,
                   reason: str = None, compare: bool = True) -> str:
    """「本次更新」要点：条数变化 + 数据源规模 + 格式事实。

    `baseline` 为空表示不做对比，`reason` 说明为什么（旧口径正文 / 缺行）；
    `compare=False` 时完全不提基线（补写历史正文用）。
    """
    total = counts['msp_full.dat']
    label = previous_tag or '上一版'
    comparable = bool(baseline) and baseline.get('msp_full.dat') is not None

    note = None
    if compare:
        if comparable:
            diff = total - baseline['msp_full.dat']
            if diff == 0:
                note = f'与 {label} 持平'
            else:
                note = f'较 {label} {"多" if diff > 0 else "少"} {abs(diff):,} 条'
        elif reason == 'legacy':
            note = f'{label} 正文是旧口径，本期不做对比'
        elif reason == 'partial':
            note = f'{label} 正文缺少 msp_full.dat 行，本期不做对比'
        elif previous_tag:
            note = f'未提供 {label} 的正文，本期不做对比'
        else:
            note = '首个版本，无对比基线'

    head = f'- 词条总数 **{total:,}**' + (f'（{note}）' if note else '')
    lines = [head]

    if compare and comparable:
        per_tier = ' · '.join(
            f"{name.removesuffix('.dat').removeprefix('msp_')} "
            f"{format_delta(counts[name], baseline.get(name))}"
            for name in ('msp_lite.dat', 'msp_standard.dat', 'msp_full.dat')
        )
        lines.append(f'- 各档变化：{per_tier}')

    stats = _changelog_stats(changelog_path)
    if stats.get('total'):
        source = f"- 数据源（本次 merge）：去重后 {stats['total']:,} 条"
        if stats.get('writable'):
            source += f"，其中可写入 DAT {stats['writable']:,} 条"
        lines.append(source)

    lines.append(f'- 二进制格式：`{MAGIC.decode()}` 头部 {HEADER_SIZE} 字节 / 版本 {HEADER_VERSION}'
                 f'（布局见 docs/ISSUE3_DIAGNOSIS.md）')
    return '\n'.join(lines)


TABLE_HEADER = '| 文件 | 词条数 | 较上版 | 大小 | 用途 |\n|:---|---:|---:|---:|:---|'
TABLE_HEADER_PLAIN = '| 文件 | 词条数 | 大小 | 用途 |\n|:---|---:|---:|:---|'


def render_notes(template: str, tag: str, changes: str, table: str,
                 table_header: str = TABLE_HEADER) -> str:
    """替换模板占位符；占位符缺失时直接报错，避免发出缺内容的正文字。"""
    values = {'{{TAG}}': tag, '{{CHANGES}}': changes, '{{TABLE}}': table,
              '{{TABLE_HEADER}}': table_header}
    for placeholder in values:
        if template.count(placeholder) != 1:
            raise ValueError(
                f'模板占位符 {placeholder} 出现 {template.count(placeholder)} 次（应为 1 次）')
    for placeholder, value in values.items():
        template = template.replace(placeholder, value)
    return template


def main() -> int:
    parser = argparse.ArgumentParser(description='生成 Release 正文（词条数取自 DAT 解析）')
    parser.add_argument('--tag', required=True, help='Release tag，如 v2026.12.01')
    parser.add_argument('--dat-dir', default='.', help='四个 DAT 所在目录（CI 为仓库根）')
    parser.add_argument('--template', default=str(ROOT / 'docs' / 'release-notes-template.md'),
                        help='正文模板路径')
    parser.add_argument('--previous-body', default=None,
                        help='上一版 Release 正文（用于算「较上版」变化），缺省不做对比')
    parser.add_argument('--previous-tag', default=None, help='上一版 tag，仅用于正文措辞')
    parser.add_argument('--no-compare', action='store_true',
                        help='不输出「较上版」列与基线说明（补写历史正文时用）')
    parser.add_argument('--changelog', default=str(ROOT / 'CHANGELOG.md'),
                        help='merge 生成的 CHANGELOG（取数据源规模）')
    parser.add_argument('--output', default='release_notes.md', help='输出文件路径')
    args = parser.parse_args()

    template_path = Path(args.template)
    if not template_path.is_file():
        print(f'错误: 模板不存在: {template_path}', file=sys.stderr)
        return 1

    dat_dir = Path(args.dat_dir)
    previous = {}
    previous_trusted = False
    baseline = {}
    reason = None
    compare = not args.no_compare
    if args.previous_body and compare:
        previous_path = Path(args.previous_body)
        if not previous_path.is_file():
            print(f'错误: 上一版正文不存在: {previous_path}', file=sys.stderr)
            return 1
        previous, previous_trusted = parse_previous_counts(
            previous_path.read_text(encoding='utf-8'))
        if not previous_trusted:
            reason = 'legacy'
        elif any(name not in previous for name in FILES):
            reason = 'partial'
        else:
            baseline = previous

    try:
        counts = collect_counts(dat_dir)
        table = render_table(dat_dir, counts, baseline, compare=compare)
        changes = render_changes(counts, baseline, args.previous_tag,
                                 Path(args.changelog), reason=reason, compare=compare)
        notes = render_notes(template_path.read_text(encoding='utf-8'),
                             args.tag, changes, table,
                             TABLE_HEADER if compare else TABLE_HEADER_PLAIN)
    except (FileNotFoundError, ValueError) as exc:
        print(f'错误: {exc}', file=sys.stderr)
        return 1

    output = Path(args.output)
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text(notes, encoding='utf-8')
    print(f'已生成 {output}（{len(FILES)} 个产物，词条数取自文件解析）')
    return 0


if __name__ == '__main__':
    sys.exit(main())
