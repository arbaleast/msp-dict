"""README 统计更新脚本与新版文档的契约测试。

CI 每次构建后都会运行 scripts/update_readme.py 刷新下载表、hero 文案与构建日期；
这里守住「能更新」与「幂等」两条，避免 README 改版后正则静默失配。
"""

import importlib.util
import json
import os
import shutil
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT))

from src.builder_win10 import Win10MSPinyinBuilder  # noqa: E402

_spec = importlib.util.spec_from_file_location(
    'update_readme_script', ROOT / 'scripts' / 'update_readme.py')
update_readme = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(update_readme)

STATS = {
    'msp_lite.dat': {'count': 19_992, 'size': 890_290},
    'msp_standard.dat': {'count': 49_202, 'size': 2_235_096},
    'msp_full.dat': {'count': 1_015_471, 'size': 54_992_528},
    'msp_win10.dat': {'count': 19_992, 'size': 890_290},
}


def test_render_stats_block_is_fixed_table():
    block = update_readme.render_stats_block(STATS)

    assert '| 文件 | 词条数 | 大小 | 适用场景 |' in block
    assert '| **msp_lite.dat** | 19,992 | 869 KB | 核心主力档，旧版设置页可用（≤20 万条） |' in block
    assert '| msp_standard.dat | 49,202 | ~2 MB | 扩充档，含单字，适合新版 App |' in block
    assert '| msp_full.dat | 1,015,471 | ~52 MB | 全量归档，仅供存档 / 转其他输入法 |' in block
    # 兼容副本不再占主表一行，改为表下备注
    assert '| msp_win10.dat |' not in block
    assert '> `msp_win10.dat`（19,992 条，869 KB）是 `msp_lite.dat` 的字节副本，仅为兼容旧下载链接。' in block
    assert block.startswith(update_readme.STATS_START)
    assert block.endswith(update_readme.STATS_END)


def test_update_readme_rewrites_stats_and_is_idempotent(tmp_path):
    readme = tmp_path / 'README.md'
    shutil.copyfile(ROOT / 'README.md', readme)

    changed = {
        'msp_lite.dat': {'count': 12_345, 'size': 512_000},
        'msp_standard.dat': {'count': 45_678, 'size': 3_000_000},
        'msp_full.dat': {'count': 999_999, 'size': 40_000_000},
        'msp_win10.dat': {'count': 12_345, 'size': 512_000},
    }
    assert update_readme.update_readme(readme, changed) is True
    first = readme.read_text(encoding='utf-8')

    assert '| **msp_lite.dat** | 12,345 | 500 KB | 核心主力档，旧版设置页可用（≤20 万条） |' in first
    assert '| msp_standard.dat | 45,678 | ~3 MB |' in first
    assert '| msp_full.dat | 999,999 | ~38 MB |' in first
    assert first.count(update_readme.STATS_START) == 1
    assert '<strong>99万+</strong> 条有效词条' in first   # 居中头部宣传语随全量词条数变化
    assert '词条-99万+-blue' in first            # 顶部徽章同步
    assert '<!-- BUILD_DATE:' in first

    # 同一份数据再跑一次不应再产生改动（CI 每次构建都会刷新，必须幂等）
    assert update_readme.update_readme(readme, changed) is False
    assert readme.read_text(encoding='utf-8') == first


def test_tagline_block_is_rewritten_not_duplicated(tmp_path):
    """宣传语区块必须被整体替换，而不是追加出第二份。"""
    readme = tmp_path / 'README.md'
    shutil.copyfile(ROOT / 'README.md', readme)

    changed = dict(STATS)
    changed['msp_full.dat'] = {'count': 2_000_000, 'size': 40_000_000}
    assert update_readme.update_readme(readme, changed) is True
    text = readme.read_text(encoding='utf-8')

    assert text.count(update_readme.TAGLINE_START) == 1
    assert text.count(update_readme.TAGLINE_END) == 1
    assert '<strong>200万+</strong>' in text

def _write_dat(path, words, timestamp=1600000000):
    """写一个只含指定词条的真实 DAT，返回实际写入条数。"""
    builder = Win10MSPinyinBuilder(timestamp=timestamp)
    for word, pinyin in words:
        builder.add_word(word, pinyin, rank=100)
    path.write_bytes(builder.build())
    return len(words)


def test_load_stats_prefers_parsed_dat_over_summary(tmp_path):
    """README 词条数以文件解析为准：摘要自述与文件不符时不得采信摘要。"""
    written = _write_dat(tmp_path / 'msp_lite.dat', [('北京', 'beijing'), ('中国', 'zhongguo')])
    (tmp_path / 'build_summary.json').write_text(json.dumps({
        'profiles': [{'file': 'msp_lite.dat', 'entries': 999_999, 'size_bytes': 123}],
    }), encoding='utf-8')

    stats = update_readme.load_stats(tmp_path)

    assert stats['msp_lite.dat']['count'] == written
    assert stats['msp_lite.dat']['size'] == (tmp_path / 'msp_lite.dat').stat().st_size
    # 不再用 lite 合成 win10：没有该文件就不写兼容副本那条
    assert 'msp_win10.dat' not in stats


def test_load_stats_falls_back_to_summary_without_dat(tmp_path):
    (tmp_path / 'build_summary.json').write_text(json.dumps({
        'profiles': [{'file': 'msp_lite.dat', 'entries': 199, 'size_bytes': 4096}],
    }), encoding='utf-8')

    stats = update_readme.load_stats(tmp_path)

    assert stats['msp_lite.dat'] == {'count': 199, 'size': 4096}
    assert 'msp_win10.dat' not in stats


def test_load_stats_rejects_untrusted_dat(tmp_path):
    """文件损坏时不得回退摘要、不得写 0 条：必须失败，让调用方停下。"""
    (tmp_path / 'msp_lite.dat').write_bytes(b'mschxudp')   # 截断，解析必失败
    (tmp_path / 'build_summary.json').write_text(json.dumps({
        'profiles': [{'file': 'msp_lite.dat', 'entries': 123_456, 'size_bytes': 71}],
    }), encoding='utf-8')

    with pytest.raises(update_readme.StatsError):
        update_readme.load_stats(tmp_path)


def test_load_stats_reports_win10_copy_divergence(tmp_path, capsys):
    """兼容副本与 lite 不一致时如实展示，不静默抹平。"""
    _write_dat(tmp_path / 'msp_lite.dat', [('北京', 'beijing'), ('中国', 'zhongguo')])
    _write_dat(tmp_path / 'msp_win10.dat', [('北京', 'beijing')])

    stats = update_readme.load_stats(tmp_path)

    assert stats['msp_lite.dat']['count'] == 2
    assert stats['msp_win10.dat']['count'] == 1
    assert 'msp_win10.dat 与 msp_lite.dat 不一致' in capsys.readouterr().out


def test_main_returns_failure_without_touching_readme(tmp_path, monkeypatch):
    """接线验证：解析不可信时 main 返回 1，README 保持原样。"""
    readme = tmp_path / 'README.md'
    readme.write_text(
        '# t\n' + update_readme.STATS_START + '\n| **msp_lite.dat** | 1 | ~1 MB | x |\n'
        + update_readme.STATS_END + '\n', encoding='utf-8')
    before = readme.read_text(encoding='utf-8')
    (tmp_path / 'msp_lite.dat').write_bytes(b'mschxudp')

    monkeypatch.setattr(update_readme, 'ROOT', tmp_path)

    assert update_readme.main() == 1
    assert readme.read_text(encoding='utf-8') == before


def test_load_stats_rejects_corrupt_newest_even_with_older_copy(tmp_path):
    """最新一份损坏时不得退回旧副本 —— 那等于把上一批数字当成这次结果发布。"""
    dist = tmp_path / '.tmp' / 'dist'
    dist.mkdir(parents=True)
    old = tmp_path / 'msp_lite.dat'
    _write_dat(old, [('北京', 'beijing')])
    os.utime(old, (1_600_000_000, 1_600_000_000))

    newest = dist / 'msp_lite.dat'
    newest.write_bytes(b'mschxudp')          # 截断，解析必失败
    os.utime(newest, (1_700_000_000, 1_700_000_000))

    with pytest.raises(update_readme.StatsError):
        update_readme.load_stats(tmp_path)


def test_stale_summary_from_other_batch_does_not_warn(tmp_path, capsys):
    """摘要与 DAT 来自不同批次时不报假警（以文件为准，但不制造噪音）。"""
    dist = tmp_path / '.tmp' / 'dist'
    dist.mkdir(parents=True)
    _write_dat(dist / 'msp_lite.dat', [('北京', 'beijing'), ('中国', 'zhongguo'),
                                       ('上海', 'shanghai')])
    (tmp_path / 'build_summary.json').write_text(json.dumps({
        'profiles': [{'file': 'msp_lite.dat', 'entries': 2, 'size_bytes': 1}],
    }), encoding='utf-8')

    stats = update_readme.load_stats(tmp_path)

    assert stats['msp_lite.dat']['count'] == 3
    assert '摘要自述' not in capsys.readouterr().out


def test_same_batch_summary_drift_warns(tmp_path, capsys):
    """同一目录下摘要与文件不符必须告警。"""
    dist = tmp_path / '.tmp' / 'dist'
    dist.mkdir(parents=True)
    _write_dat(dist / 'msp_lite.dat', [('北京', 'beijing'), ('中国', 'zhongguo')])
    (dist / 'build_summary.json').write_text(json.dumps({
        'profiles': [{'file': 'msp_lite.dat', 'entries': 9, 'size_bytes': 1}],
    }), encoding='utf-8')

    stats = update_readme.load_stats(tmp_path)

    assert stats['msp_lite.dat']['count'] == 2
    assert '摘要自述 9 条' in capsys.readouterr().out


def test_render_flags_diverged_compat_copy():
    """兼容副本与 lite 分化时，表格文案不能再声称「= msp_lite.dat」。"""
    stats = {
        'msp_lite.dat': {'count': 2, 'size': 150},
        'msp_win10.dat': {'count': 1, 'size': 106},
    }
    block = update_readme.render_stats_block(stats)

    assert '> `msp_win10.dat`（1 条，106 B）与 `msp_lite.dat` 不一致，见构建日志；表内按各自文件如实展示。' in block
    assert '仅为兼容旧下载链接' not in block


def test_render_keeps_copy_label_when_identical():
    stats = {
        'msp_lite.dat': {'count': 2, 'size': 150},
        'msp_win10.dat': {'count': 2, 'size': 150},
    }
    block = update_readme.render_stats_block(stats)

    assert '> `msp_win10.dat`（2 条，150 B）是 `msp_lite.dat` 的字节副本，仅为兼容旧下载链接。' in block


def test_multiple_copies_with_different_counts_warn(tmp_path, capsys):
    """同名产物分处两个目录且条数不同：告警并取 mtime 更新的那份。"""
    dist = tmp_path / '.tmp' / 'dist'
    dist.mkdir(parents=True)
    _write_dat(tmp_path / 'msp_lite.dat', [('北京', 'beijing')])
    _write_dat(dist / 'msp_lite.dat', [('北京', 'beijing'), ('中国', 'zhongguo')])
    os.utime(tmp_path / 'msp_lite.dat', (1_600_000_000, 1_600_000_000))
    os.utime(dist / 'msp_lite.dat', (1_700_000_000, 1_700_000_000))

    stats = update_readme.load_stats(tmp_path)

    assert stats['msp_lite.dat']['count'] == 2
    assert '存在多份产物且条数不同' in capsys.readouterr().out


def test_render_stats_block_for_empty_stats():
    """没有任何档位数据时返回空串，不发只有表头的空表。"""
    assert update_readme.render_stats_block({}) == ''
