"""Release 正文表格契约：词条数必须来自 DAT 解析，而不是构建摘要的自述。

背景：Issue 观察到「Release / README 写的词条数」与「下载回来的文件实际词条数」
不一致。摘要里的 entries 是构建器自己的计数，只有回读二进制才等于文件的真值，
因此发布正文必须解析 DAT 生成。
"""

import json
import os
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT))

from src.builder_win10 import Win10MSPinyinBuilder  # noqa: E402


def write_dat(path: Path, words, timestamp: int = 1600000000) -> int:
    """写一个只含指定词条的 DAT，返回实际写入条数。"""
    builder = Win10MSPinyinBuilder(timestamp=timestamp)
    for word, pinyin in words:
        builder.add_word(word, pinyin, rank=100)
    path.write_bytes(builder.build())
    return len(words)


def run_notes(dat_dir: Path, output: Path, tag: str = 'vTEST',
              template: Path = ROOT / 'docs' / 'release-notes-template.md',
              previous_body: Path = None, previous_tag: str = None, changelog: Path = None,
              no_compare: bool = False):
    cmd = [sys.executable, 'scripts/gen_release_notes.py',
           '--tag', tag, '--dat-dir', str(dat_dir),
           '--template', str(template), '--output', str(output)]
    if previous_body is not None:
        cmd += ['--previous-body', str(previous_body)]
    if previous_tag is not None:
        cmd += ['--previous-tag', previous_tag]
    if changelog is not None:
        cmd += ['--changelog', str(changelog)]
    if no_compare:
        cmd += ['--no-compare']
    env = {**os.environ, 'PYTHONUTF8': '1', 'PYTHONIOENCODING': 'utf-8'}
    return subprocess.run(cmd, cwd=ROOT, capture_output=True, text=True,
                          encoding='utf-8', env=env)


def test_table_counts_come_from_dat_parse(tmp_path):
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    write_dat(dat_dir / 'msp_lite.dat', [('北京', 'beijing'), ('中国', 'zhongguo'), ('上海', 'shanghai')])
    write_dat(dat_dir / 'msp_standard.dat', [('北京', 'beijing'), ('中国', 'zhongguo'),
                                            ('上海', 'shanghai'), ('广州', 'guangzhou')])
    write_dat(dat_dir / 'msp_full.dat', [('北京', 'beijing'), ('中国', 'zhongguo'),
                                        ('上海', 'shanghai'), ('广州', 'guangzhou'),
                                        ('深圳', 'shenzhen')])
    # 兼容副本必须与 lite 一致，这里照构建脚本的做法直接复制
    (dat_dir / 'msp_win10.dat').write_bytes((dat_dir / 'msp_lite.dat').read_bytes())

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output)

    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')

    assert '## vTEST' in notes
    assert '| **msp_lite.dat** | 3 |' in notes
    assert '| msp_standard.dat | 4 |' in notes
    assert '| msp_full.dat | 5 |' in notes
    assert '| msp_win10.dat | 3 |' in notes


def test_summary_self_report_never_wins(tmp_path):
    """摘要里的 entries 若与文件不符，正文仍以文件为准（不得采信摘要）。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    write_dat(dat_dir / 'msp_lite.dat', [('北京', 'beijing'), ('中国', 'zhongguo')])
    write_dat(dat_dir / 'msp_standard.dat', [('北京', 'beijing'), ('中国', 'zhongguo')])
    write_dat(dat_dir / 'msp_full.dat', [('北京', 'beijing'), ('中国', 'zhongguo')])
    (dat_dir / 'msp_win10.dat').write_bytes((dat_dir / 'msp_lite.dat').read_bytes())
    # 伪造一份自述条数错误的摘要，放在发布目录里
    (dat_dir / 'build_summary.json').write_text(json.dumps({
        'profiles': [{'file': 'msp_lite.dat', 'entries': 999_999, 'size_bytes': 1}],
    }), encoding='utf-8')

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output)

    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')
    assert '| **msp_lite.dat** | 2 |' in notes
    assert '999,999' not in notes


def test_missing_dat_is_reported(tmp_path):
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    write_dat(dat_dir / 'msp_lite.dat', [('北京', 'beijing')])

    result = run_notes(dat_dir, tmp_path / 'release_notes.md')

    assert result.returncode == 1
    assert 'msp_standard.dat' in result.stderr


def test_corrupt_dat_is_rejected(tmp_path):
    """损坏的 DAT 不得被当成 0 条写进正文，必须失败退出。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    for name in ('msp_lite.dat', 'msp_standard.dat', 'msp_full.dat', 'msp_win10.dat'):
        (dat_dir / name).write_bytes(b'mschxudp')

    result = run_notes(dat_dir, tmp_path / 'release_notes.md')

    assert result.returncode == 1
    assert 'msp_lite.dat' in result.stderr
    assert not (tmp_path / 'release_notes.md').exists()


def test_template_without_placeholder_fails(tmp_path):
    """模板占位符缺失时不能发出没有表格的正文。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    write_dat(dat_dir / 'msp_lite.dat', [('北京', 'beijing')])
    for name in ('msp_standard.dat', 'msp_full.dat'):
        write_dat(dat_dir / name, [('北京', 'beijing')])
    (dat_dir / 'msp_win10.dat').write_bytes((dat_dir / 'msp_lite.dat').read_bytes())
    template = tmp_path / 'broken.md'
    template.write_text('## {{TAG}}\n\n{{CHANGES}}\n\n没有表格占位符\n', encoding='utf-8')

    result = run_notes(dat_dir, tmp_path / 'out.md', template=template)

    assert result.returncode == 1
    assert '{{TABLE}}' in result.stderr


def _write_all(dat_dir: Path, sizes):
    """按 {档位: 词条数} 写出产物（win10 由 lite 复制而来，不要传进来）。"""
    assert 'msp_win10.dat' not in sizes
    for name, count in sizes.items():
        words = [('北京', 'beijing'), ('中国', 'zhongguo'), ('上海', 'shanghai'),
                 ('广州', 'guangzhou'), ('深圳', 'shenzhen')][:count]
        write_dat(dat_dir / name, words)
    (dat_dir / 'msp_win10.dat').write_bytes((dat_dir / 'msp_lite.dat').read_bytes())


def test_delta_against_previous_release(tmp_path):
    """「较上版」列与更新要点都来自上一版正文的条数，不是猜的。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 3, 'msp_standard.dat': 4, 'msp_full.dat': 5})

    previous = tmp_path / 'prev.md'
    previous.write_text(
        '<!-- entries: dat-parse -->\n'
        '| **msp_lite.dat** | 3 | 9 MB | x |\n'
        '| msp_standard.dat | 5 | 41 MB | x |\n'
        '| msp_full.dat | 6 | 118 MB | x |\n'
        '| msp_win10.dat | 3 | 9 MB | x |\n',
        encoding='utf-8',
    )

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output, previous_body=previous, previous_tag='vPREV')
    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')

    assert '| **msp_lite.dat** | 3 | ±0 |' in notes
    assert '| msp_standard.dat | 4 | -1 |' in notes
    assert '| msp_full.dat | 5 | -1 |' in notes
    assert '词条总数 **5**（较 vPREV 少 1 条）' in notes
    assert '各档变化：lite ±0 · standard -1 · full -1' in notes


def test_first_release_has_no_baseline(tmp_path):
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 2, 'msp_standard.dat': 2, 'msp_full.dat': 2})

    output = tmp_path / 'release_notes.md'
    assert run_notes(dat_dir, output).returncode == 0
    notes = output.read_text(encoding='utf-8')

    assert '首个版本，无对比基线' in notes
    assert '| **msp_lite.dat** | 2 | — |' in notes


def test_changelog_source_scale_is_included(tmp_path):
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 2, 'msp_standard.dat': 2, 'msp_full.dat': 2})

    changelog = tmp_path / 'CHANGELOG.md'
    changelog.write_text(
        '## 词库统计\n\n| 指标 | 数值 |\n|------|------|\n'
        '| 去重后总词条 | 3,702,502 |\n| 可写入 DAT（有拼音） | 2,302,448 |\n',
        encoding='utf-8',
    )

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output, changelog=changelog)
    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')

    assert '去重后 3,702,502 条' in notes
    assert '可写入 DAT 2,302,448 条' in notes


def test_release_body_points_to_readme_for_setup(tmp_path):
    """安装/数据来源/校验留在 README，正文只给链接。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 2, 'msp_standard.dat': 2, 'msp_full.dat': 2})

    output = tmp_path / 'release_notes.md'
    assert run_notes(dat_dir, output).returncode == 0
    notes = output.read_text(encoding='utf-8')

    assert '### 本次更新' in notes
    assert '#导入步骤' in notes
    assert '#数据来源' in notes
    assert 'SHA256SUMS' in notes


def test_legacy_body_without_provenance_is_not_compared(tmp_path):
    """旧管线正文（条数来自摘要自述）不得作为「较上版」基线。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 3, 'msp_standard.dat': 4, 'msp_full.dat': 5})

    previous = tmp_path / 'prev.md'
    previous.write_text(
        '| **msp_lite.dat** | 199,580 | 9 MB | x |\n'
        '| msp_standard.dat | 793,861 | 41 MB | x |\n'
        '| msp_full.dat | 2,238,515 | 118 MB | x |\n',
        encoding='utf-8',
    )

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output, previous_body=previous, previous_tag='v2026.12.01')
    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')

    assert '（v2026.12.01 正文是旧口径，本期不做对比）' in notes
    assert '| msp_full.dat | 5 | — |' in notes
    assert '较 v2026.12.01' not in notes


def test_previous_body_without_full_row_is_not_compared(tmp_path):
    """有上一版但缺 msp_full.dat 行：不能同时说「首个版本」又给出变化。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 3, 'msp_standard.dat': 4, 'msp_full.dat': 5})

    previous = tmp_path / 'prev.md'
    previous.write_text(
        '<!-- entries: dat-parse -->\n'
        '| **msp_lite.dat** | 3 | 9 MB | x |\n',
        encoding='utf-8',
    )

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output, previous_body=previous, previous_tag='v2026.11.01')
    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')

    assert '缺少 msp_full.dat 行，本期不做对比' in notes
    assert '首个版本' not in notes
    assert '各档变化' not in notes


def test_format_line_reports_actual_constants(tmp_path):
    """格式行报告解析器常量，不再无条件断言「未变更」。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 2, 'msp_standard.dat': 2, 'msp_full.dat': 2})

    output = tmp_path / 'release_notes.md'
    assert run_notes(dat_dir, output).returncode == 0
    notes = output.read_text(encoding='utf-8')

    assert '`mschxudp` 头部 64 字节 / 版本 1' in notes
    assert '未变更' not in notes


def test_previous_body_without_tag_still_compares(tmp_path):
    """只给正文不给 tag：仍按基线对比，措辞退回「上一版」，不能说成首个版本。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 3, 'msp_standard.dat': 4, 'msp_full.dat': 5})

    previous = tmp_path / 'prev.md'
    previous.write_text(
        '<!-- entries: dat-parse -->\n'
        '| **msp_lite.dat** | 3 | x |\n'
        '| msp_standard.dat | 4 | x |\n'
        '| msp_full.dat | 4 | x |\n'
        '| msp_win10.dat | 3 | x |\n',
        encoding='utf-8',
    )

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output, previous_body=previous)
    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')

    assert '（较 上一版 多 1 条）' in notes
    assert '各档变化' in notes
    assert '首个版本' not in notes


def test_previous_tag_without_body_does_not_crash(tmp_path):
    """只给 tag 不给正文：不得抛出 KeyError，按无基线处理。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 2, 'msp_standard.dat': 2, 'msp_full.dat': 2})

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output, previous_tag='vPREV')
    assert result.returncode == 0, result.stderr
    assert '未提供 vPREV 的正文，本期不做对比' in output.read_text(encoding='utf-8')


def test_no_compare_mode_drops_delta_column(tmp_path):
    """补写历史正文时可以关掉「较上版」：不出现列头、不出现基线说明。"""
    dat_dir = tmp_path / 'dist'
    dat_dir.mkdir()
    _write_all(dat_dir, {'msp_lite.dat': 3, 'msp_standard.dat': 4, 'msp_full.dat': 5})

    output = tmp_path / 'release_notes.md'
    result = run_notes(dat_dir, output, no_compare=True)
    assert result.returncode == 0, result.stderr
    notes = output.read_text(encoding='utf-8')

    assert '| 文件 | 词条数 | 大小 | 用途 |' in notes
    assert '较上版' not in notes
    assert '首个版本' not in notes
    assert '| **msp_lite.dat** | 3 | 0 KB | **核心主力档**：日常使用首选 |' in notes
