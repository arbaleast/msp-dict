"""三档发布脚本测试：lite/standard/full + msp_win10.dat 兼容副本。"""

import json
import os
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

from src.parser import MSPinyinParser  # noqa: E402

import importlib.util  # noqa: E402

_spec = importlib.util.spec_from_file_location(
    'build_releases_script', os.path.join(ROOT, 'scripts', 'build_releases.py'))
build_releases = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(build_releases)


def run_releases(source, output_dir, *extra):
    env = {**os.environ, 'PYTHONUTF8': '1', 'PYTHONIOENCODING': 'utf-8'}
    return subprocess.run(
        [sys.executable, 'scripts/build_releases.py',
         '--input', str(source), '--output-dir', str(output_dir),
         '--timestamp', '1600000000', *extra],
        cwd=ROOT, capture_output=True, text=True, encoding='utf-8', env=env,
    )


def test_three_tiers_and_compat_copy(tmp_path):
    source = tmp_path / "msp_full.txt"
    source.write_text(
        "的\tde\t900\n"
        "中国\tzhongguo\t500\n"
        "北京\tbeijing\t300\n",
        encoding='utf-8',
    )
    output_dir = tmp_path / "dist"

    result = run_releases(source, output_dir)

    assert result.returncode == 0, result.stderr
    for name in ('msp_lite.dat', 'msp_standard.dat', 'msp_full.dat', 'msp_win10.dat'):
        assert (output_dir / name).exists(), name

    # 旧链接兼容：msp_win10.dat 与 msp_lite.dat 字节一致
    assert (output_dir / 'msp_win10.dat').read_bytes() == (output_dir / 'msp_lite.dat').read_bytes()

    lite = MSPinyinParser()
    assert lite.load(str(output_dir / 'msp_lite.dat')) == 2
    assert sorted(lite.get_all_texts()) == ["中国", "北京"]

    standard = MSPinyinParser()
    assert standard.load(str(output_dir / 'msp_standard.dat')) == 3
    assert sorted(standard.get_all_texts()) == ["中国", "北京", "的"]

    summary = json.loads((output_dir / 'build_summary.json').read_text(encoding='utf-8'))
    by_name = {p['profile']: p for p in summary['profiles']}
    assert by_name['lite']['entries'] == 2
    assert by_name['standard']['entries'] == 3
    assert by_name['full']['entries'] == 3
    # 摘要只描述覆盖规模，不再带「可直接导入 Windows」这类没有实机依据的字段
    assert 'within_reference_import_limit' not in by_name['lite']
    assert 'reference_import_limit' not in by_name['lite']
    assert all(p['validation']['exit_code'] == 0 for p in summary['profiles'])


def test_single_profile_only_builds_requested_tier(tmp_path):
    source = tmp_path / "msp_full.txt"
    lines = [f"词{chr(0x4e00 + i)}\tci{chr(97 + i)}\t{1000 - i}\n" for i in range(20)]
    source.write_text(''.join(lines), encoding='utf-8')
    output_dir = tmp_path / "dist"

    env = {**os.environ, 'PYTHONUTF8': '1', 'PYTHONIOENCODING': 'utf-8'}
    result = subprocess.run(
        [sys.executable, 'scripts/build_releases.py',
         '--input', str(source), '--output-dir', str(output_dir),
         '--profiles', 'lite', '--timestamp', '1600000000'],
        cwd=ROOT, capture_output=True, text=True, encoding='utf-8', env=env,
    )

    assert result.returncode == 0, result.stderr
    parser = MSPinyinParser()
    assert parser.load(str(output_dir / 'msp_lite.dat')) == 20
    assert not (output_dir / 'msp_standard.dat').exists()
    assert (output_dir / 'msp_win10.dat').exists()

def test_summary_records_parsed_entry_count(tmp_path):
    """摘要必须同时记录构建器计数与回读文件计数，两者相等才算发布可信。"""
    source = tmp_path / "msp_full.txt"
    source.write_text(
        "的\tde\t900\n"
        "中国\tzhongguo\t500\n"
        "北京\tbeijing\t300\n",
        encoding='utf-8',
    )
    output_dir = tmp_path / "dist"

    result = run_releases(source, output_dir)
    assert result.returncode == 0, result.stderr

    summary = json.loads((output_dir / 'build_summary.json').read_text(encoding='utf-8'))
    expected = {'lite': 2, 'standard': 3, 'full': 3}
    by_profile = {item['profile']: item for item in summary['profiles']}
    for profile, count in expected.items():
        item = by_profile[profile]
        assert item['entries'] == count
        assert item['entries_parsed'] == count
        parsed = MSPinyinParser()
        assert parsed.load(str(output_dir / item['file'])) == count


def test_count_drift_detects_summary_vs_file_mismatch():
    """漂移检测是发布前的硬闸门：摘要自述与文件解析不等即视为失败。"""
    records = [
        {'file': 'msp_lite.dat', 'entries': 2, 'entries_parsed': 2},
        {'file': 'msp_full.dat', 'entries': 2238515, 'entries_parsed': 2238292},
    ]
    assert build_releases.count_drift(records) == [
        {'file': 'msp_full.dat', 'summary': 2238515, 'parsed': 2238292},
    ]
    assert build_releases.count_drift([{'file': 'a.dat', 'entries': 1, 'entries_parsed': 1}]) == []


def test_compat_problems_detects_non_copy(tmp_path):
    """兼容副本必须是字节副本，否则发布闸门拦下。"""
    source = tmp_path / "msp_full.txt"
    source.write_text("北京\tbeijing\t300\n中国\tzhongguo\t200\n", encoding='utf-8')
    output_dir = tmp_path / "dist"
    assert run_releases(source, output_dir).returncode == 0

    assert build_releases.compat_problems(output_dir) == []

    (output_dir / 'msp_win10.dat').write_bytes(b'not-the-same')
    assert build_releases.compat_problems(output_dir) == [
        'msp_win10.dat 与 msp_lite.dat 不是字节副本',
    ]
