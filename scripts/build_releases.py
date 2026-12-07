#!/usr/bin/env python3
"""
构建三档发布词库（Issue #3）

从合并后的全量文本（默认 .tmp/msp_full.txt，按词频降序）生成：

    msp_lite.dat      核心主力档，≤ 200,000 条，剔除单字/长句
    msp_standard.dat  全能进阶档，≤ 800,000 条
    msp_full.dat      全量档，不截断（仅存档/转其他输入法）

三档正式产物**默认内置诊断探针**（首/尾各一条，见 src/canary.py）并生成同名
``msp_<profile>.json`` manifest，供 ``msp-dict check-canary`` 四维校验。
本地想要纯净词库用 ``--no-canary``。
产物默认写入 .tmp/dist/，不在仓库根生成散落文件。

用法:
    python scripts/build_releases.py
    python scripts/build_releases.py --input .tmp/msp_full.txt --output-dir .tmp/dist
    python scripts/build_releases.py --no-canary            # 不含探针的纯净构建
    python scripts/build_releases.py --output-dir . --summary build_summary.json   # CI
"""

import argparse
import json
import shutil
import sys
import time
from pathlib import Path

ROOT = Path(__file__).parent.parent
sys.path.insert(0, str(ROOT))

from src.builder_win10 import Win10MSPinyinBuilder  # noqa: E402
from src.canary import (  # noqa: E402
    CANARY_SOURCE_RANK,
    build_manifest,
    locate_probes,
    resolve_probes,
    write_manifest,
)
from src.profiles import PROFILES, get_profile  # noqa: E402
from src.parser import MSPinyinParser  # noqa: E402
from src.validator import DatValidator  # noqa: E402


def build_one(profile_name: str, source: Path, output_dir: Path,
              timestamp: int, validate: bool = True, probes=()) -> dict:
    """构建单档正式产物；``probes`` 非空时把探针注入同一文件并写 manifest。

    探针在普通词条完成筛选/截断之后注入，且为它们预留 ``limit - len(probes)``
    个普通名额，因此总量不会突破档位上限。
    """
    profile = get_profile(profile_name)
    builder = Win10MSPinyinBuilder(timestamp=timestamp)
    probes = list(probes)

    limit = profile.limit
    if probes and limit is not None:
        limit = max(0, limit - len(probes))

    selected = builder.add_from_text_file(
        str(source),
        min_freq=profile.min_freq,
        exclude_single=profile.exclude_single,
        max_word_units=profile.max_word_units,
        limit=limit,
        extended_ratio=profile.extended_ratio,
        extended_max_word_units=profile.extended_max_word_units,
        extended_min_word_units=profile.extended_min_word_units,
    )
    for probe in probes:
        builder.add_word(probe.word, probe.pinyin, CANARY_SOURCE_RANK)

    output = output_dir / f"msp_{profile.name}.dat"
    data = builder.build()
    output.write_bytes(data)

    # 回读二进制：摘要里的 entries 是构建器自述，只有解析出来的条数才是文件真值
    parsed_count = MSPinyinParser().load(str(output))

    record = {
        'profile': profile.name,
        'label': profile.label,
        'source': str(source),
        'file': output.name,
        'selected': selected,
        'entries': builder.stats.accepted,
        'entries_parsed': parsed_count,
        'size_bytes': output.stat().st_size,
        'size_mb': round(output.stat().st_size / 1024 / 1024, 2),
        'canary_entry_count': len(probes),
        'build': builder.stats.to_dict(),
    }

    if probes:
        located = locate_probes(data, probes)
        manifest = build_manifest(
            profile=profile.name,
            dat_path=output,
            data=data,
            selected_entry_count=selected,
            located=located,
            generated_at=time.strftime('%Y-%m-%dT%H:%M:%S%z', time.localtime(timestamp)),
        )
        manifest_path = output_dir / f"msp_{profile.name}.json"
        write_manifest(manifest_path, manifest)
        record['manifest'] = manifest_path.name
        record['probes'] = manifest['probes']
        record['canary_ok'] = all(item['found'] for item in located)

    print(f"[{profile.name}] {profile.describe()}")
    print(f"  读取 {selected:,} 条 -> 写入 {builder.stats.accepted:,} 条，"
          f"{record['size_mb']:.2f} MB ({record['file']})")
    print(f"  清洗: {builder.stats.summary()}")
    print(f"  回读: 文件内 {parsed_count:,} 条"
          f"{'' if parsed_count == builder.stats.accepted else '（与构建计数不一致！）'}")
    if probes:
        for item in record['probes']:
            mark = '✅' if item['physical_index'] is not None else '❌'
            print(f"  {mark} 探针 {item['pinyin']} → {item['word']}  "
                  f"物理索引 {item['physical_index']}, 候选位 {item['rank']}")
        print(f"  manifest: {record['manifest']}")

    if validate:
        report = DatValidator(now=timestamp).validate(str(output))
        record['validation'] = {
            'exit_code': report.exit_code,
            'verdict': report.verdict,
            'issues': [
                {
                    'category': issue.category,
                    'severity': issue.severity,
                    'code': issue.code,
                    'message': issue.message,
                    'count': issue.count,
                }
                for issue in report.issues
            ],
        }
        status = 'OK' if report.exit_code == 0 else f'FAILED(exit={report.exit_code})'
        print(f"  校验: {status} — {report.verdict}")
        if report.exit_code != 0:
            for issue in report.issues:
                if issue.severity == 'error':
                    print(f"    ❌ {issue.message} ({issue.count:,})")
    return record


def count_drift(records) -> list:
    """摘要自述与文件解析不一致的档位（发布前的硬闸门）。

    entries 来自构建器自己的计数器，entries_parsed 来自回读 DAT；只有后者等于
    用户下载后真实可解析的条数，两者不等说明写盘阶段丢了/多了词条。
    """
    drift = []
    for record in records:
        summary = record.get('entries')
        parsed = record.get('entries_parsed')
        if summary is None or parsed is None or summary != parsed:
            drift.append({'file': record.get('file'), 'summary': summary, 'parsed': parsed})
    return drift


def compat_problems(output_dir: Path) -> list:
    """`msp_win10.dat` 必须是 `msp_lite.dat` 的字节副本（旧下载链接承诺）。"""
    lite = output_dir / 'msp_lite.dat'
    win10 = output_dir / 'msp_win10.dat'
    if not lite.is_file() or not win10.is_file():
        return [f'缺少兼容副本: {lite.name} / {win10.name}']
    if lite.read_bytes() != win10.read_bytes():
        return [f'{win10.name} 与 {lite.name} 不是字节副本']
    lite_count = MSPinyinParser().load(str(lite))
    win10_count = MSPinyinParser().load(str(win10))
    if lite_count != win10_count:
        return [f'{win10.name} ({win10_count:,}) 与 {lite.name} ({lite_count:,}) 条数不一致']
    return []


def build_canary(profile_name: str, source: Path, output_dir: Path,
                 timestamp: int, probes) -> dict:
    """构建带诊断探针的独立产物（msp_<profile>_canary.dat + .json）。

    正式产物（msp_lite.dat 等）不受影响：探针只写进 *_canary.dat，
    且普通词条在读取阶段就预留了 canary_count 个名额，总数严格 ≤ Profile 上限。
    """
    profile = get_profile(profile_name)
    builder = Win10MSPinyinBuilder(timestamp=timestamp)

    limit = profile.limit
    if limit is not None:
        limit = max(0, limit - len(probes))

    normal_selected = builder.add_from_text_file(
        str(source),
        min_freq=profile.min_freq,
        exclude_single=profile.exclude_single,
        max_word_units=profile.max_word_units,
        limit=limit,
        extended_ratio=profile.extended_ratio,
        extended_max_word_units=profile.extended_max_word_units,
        extended_min_word_units=profile.extended_min_word_units,
    )
    for probe in probes:
        builder.add_word(probe.word, probe.pinyin, CANARY_SOURCE_RANK)

    output = output_dir / f"msp_{profile.name}_canary.dat"
    data = builder.build()
    output.write_bytes(data)

    # 回读二进制文件确认探针的真实物理位置（不靠内存顺序）
    located = locate_probes(data, probes)
    manifest_path = output_dir / f"msp_{profile.name}_canary.json"
    manifest = build_manifest(
        profile=profile.name,
        dat_path=output,
        data=data,
        selected_entry_count=normal_selected,
        located=located,
        generated_at=time.strftime('%Y-%m-%dT%H:%M:%S%z', time.localtime(timestamp)),
    )
    write_manifest(manifest_path, manifest)

    missing = [i for i in located if not i['found']]
    print(f"[{profile.name}-canary] {profile.describe()}")
    print(f"  读取 {normal_selected:,} 条 + 探针 {len(probes)} 个 -> "
          f"写入 {builder.stats.accepted:,} 条，{output.stat().st_size / 1024 / 1024:.2f} MB")
    for item in located:
        if item['found']:
            print(f"  ✅ {item['pinyin']} → {item['word']}  "
                  f"物理索引 {item['physical_index']}, 偏移 0x{item['byte_offset']:X}, "
                  f"候选位 {item['rank']}")
        else:
            print(f"  ❌ {item['pinyin']} → {item['word']} 未写入文件！")
    print(f"  manifest: {manifest_path}")

    return {
        'profile': profile.name,
        'file': output.name,
        'manifest': manifest_path.name,
        'entries': builder.stats.accepted,
        'normal_entry_count': normal_selected,
        'canary_entry_count': len(probes),
        'size_bytes': output.stat().st_size,
        'probes': manifest['probes'],
        'ok': not missing,
    }

def main() -> int:
    parser = argparse.ArgumentParser(description='构建 lite/standard/full 三档词库')
    parser.add_argument('--input', default=str(ROOT / '.tmp' / 'msp_full.txt'),
                        help='合并后的全量文本（词条\\t拼音\\t词频，按词频降序）')
    parser.add_argument('--output-dir', default=str(ROOT / '.tmp' / 'dist'),
                        help='输出目录（默认 .tmp/dist/）')
    parser.add_argument('--profiles', default='lite,standard,full',
                        help='要构建的档位，逗号分隔')
    parser.add_argument('--timestamp', type=int, default=0,
                        help='写入文件头的 Unix 时间戳（0 = 当前时间）')
    parser.add_argument('--summary', default='build_summary.json',
                        help='构建摘要 JSON 文件名（相对 --output-dir）')
    canary_group = parser.add_mutually_exclusive_group()
    canary_group.add_argument('--no-canary', action='store_true',
                              help='不注入诊断探针，生成纯净词库（本地构建用）')
    canary_group.add_argument('--with-canary', action='store_true',
                              help='兼容旧流程：除默认内置探针外，再额外产出独立的 '
                                   'msp_<profile>_canary.dat + .json')
    parser.add_argument('--canary-only', action='store_true',
                        help='兼容旧流程：只生成独立的 Canary 产物，不重建正式 DAT')
    parser.add_argument('--canary-pinyin', action='append',
                        help='自定义探针拼音（与 --canary-word 成对，可重复）')
    parser.add_argument('--canary-word', action='append',
                        help='自定义探针词条（与 --canary-pinyin 成对，可重复）')
    args = parser.parse_args()

    source = Path(args.input)
    if not source.exists():
        print(f"错误: 输入文件不存在: {source}", file=sys.stderr)
        return 1

    output_dir = Path(args.output_dir)
    output_dir.mkdir(parents=True, exist_ok=True)

    import time
    timestamp = args.timestamp or int(time.time())

    profiles = [p.strip() for p in args.profiles.split(',') if p.strip()]
    for name in profiles:
        if name not in PROFILES:
            print(f"错误: 未知档位 {name!r}", file=sys.stderr)
            return 1

    if args.no_canary and args.canary_only:
        print('错误: --no-canary 与 --canary-only 互斥', file=sys.stderr)
        return 1
    if args.canary_only and not args.with_canary:
        print('错误: --canary-only 需要配合 --with-canary 使用', file=sys.stderr)
        return 1

    probes = []
    if not args.no_canary:
        try:
            probes = resolve_probes(args.canary_pinyin, args.canary_word)
        except ValueError as exc:
            print(f"错误: {exc}", file=sys.stderr)
            return 1

    records = []
    if not args.canary_only:
        records = [build_one(name, source, output_dir, timestamp, probes=probes)
                   for name in profiles]

    canary_records = []
    if args.with_canary:
        for name in profiles:
            if get_profile(name).limit is None:
                print(f"[{name}-canary] 跳过：完整版没有词条上限，无需预留探针名额")
                continue
            canary_records.append(
                build_canary(name, source, output_dir, timestamp, probes))

    # 兼容旧链接：msp_win10.dat 始终等于当前推荐的 lite
    if not args.canary_only and 'lite' in profiles:
        shutil.copyfile(output_dir / 'msp_lite.dat', output_dir / 'msp_win10.dat')
        print('[compat] msp_win10.dat <- msp_lite.dat')

    # ---- 发布前硬闸门：全部判定通过后才落摘要，避免坏摘要进 artifact ----
    problems = []
    for item in count_drift(records):
        problems.append(f"{item['file']} 摘要自述 {item['summary']} 条，"
                        f"文件实际 {item['parsed']} 条")
    for record in records:
        validation = record.get('validation', {})
        if validation.get('exit_code', 0) != 0:
            detail = '; '.join(
                f"{issue['message']} ({issue.get('count', 0):,})"
                for issue in validation.get('issues', [])
                if issue.get('severity') == 'error'
            ) or validation.get('verdict', '')
            problems.append(f"{record['file']} 未通过校验: {detail}")
    if not args.canary_only and 'lite' in profiles:
        problems.extend(compat_problems(output_dir))
    for record in records:
        if record.get('manifest') and not record.get('canary_ok', True):
            problems.append(f"{record['file']} 的探针没有写进文件")
    for record in canary_records:
        if not record.get('ok', True):
            problems.append(f"{record['file']} 未通过探针回读校验")

    if problems:
        for line in problems:
            print(f"错误: {line}", file=sys.stderr)
        print("错误: 构建产物不可信，未写 build_summary.json", file=sys.stderr)
        return 1

    summary = {
        'timestamp': timestamp,
        'source': str(source),
        'canary_embedded': bool(probes),
        'probes': [{'pinyin': p.pinyin, 'word': p.word} for p in probes],
        'profiles': records,
        'canary': canary_records,
    }
    if args.canary_only:
        summary['mode'] = 'canary-only'
    summary_path = output_dir / args.summary
    summary_path.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + '\n',
                            encoding='utf-8')
    print(f'[summary] {summary_path}')
    return 0


if __name__ == '__main__':
    sys.exit(main())
