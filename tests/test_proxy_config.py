"""代理默认值回归测试。

背景：``GitHubFetcher`` 曾经把默认代理硬编码成 ``http://localhost:7893``，
并且无条件向 curl 追加 ``--proxy``；``setup_cron`` 同样把该地址写进函数默认值，
导致没有代理的机器上抓取与定时任务都是坏的。

约定：
  * 显式参数优先，其次 ``HTTPS_PROXY`` → ``HTTP_PROXY``，都没有则直连；
  * 显式空串表示**强制直连**，不读环境变量（``None`` 才回退环境变量）；
  * 最终值为空时命令行里不出现 ``--proxy``。
"""

import subprocess
import sys
import types
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parent.parent
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from crawler import schedule  # noqa: E402
from crawler.fetchers.github import GitHubFetcher  # noqa: E402


class _FakeProc:
    def __init__(self, sink):
        self.returncode = 0
        self._sink = sink

    def communicate(self, data=b''):
        self._sink.append(data.decode('utf-8'))
        return b'', b''


class _StubSubprocess:
    """记录 setup_cron 写进 crontab 的文本，不碰真实 crontab。"""

    PIPE = subprocess.PIPE

    def __init__(self):
        self.installed = []

    def run(self, *args, **kwargs):
        return types.SimpleNamespace(returncode=0, stdout='')

    def Popen(self, *args, **kwargs):
        return _FakeProc(self.installed)


def _clear_proxy_env(monkeypatch):
    for key in ('HTTPS_PROXY', 'HTTP_PROXY', 'https_proxy', 'http_proxy'):
        monkeypatch.delenv(key, raising=False)


def _cron_line(extra: str) -> str:
    """期望的 cron 命令行（整行字面量，锁住引号与 ``#`` 前的空格）。"""
    return (
        f'{schedule.CRON_SCHEDULE} cd "{schedule.PROJECT_ROOT}" && '
        f'"{sys.executable}" -m crawler.cli update --all --mspinyin '
        f'"/tmp/x.dat"{extra} #mspinyin-crawler'
    )


def _install_cron(monkeypatch, proxy):
    stub = _StubSubprocess()
    monkeypatch.setattr(schedule, 'subprocess', stub)
    monkeypatch.setattr(schedule, 'cron_available', lambda: True)
    assert schedule.setup_cron(mspinyin_path='/tmp/x.dat', proxy=proxy) == 0
    return stub.installed[-1].splitlines()


def test_github_fetcher_omits_proxy_flag_without_proxy(monkeypatch):
    _clear_proxy_env(monkeypatch)

    fetcher = GitHubFetcher()
    assert fetcher.proxy == ''
    assert fetcher.curl_cmd == ['curl', '-s']

    # 显式传入时仍然生效，且排在 --proxy 之后
    explicit = GitHubFetcher(proxy='http://127.0.0.1:7893')
    assert explicit.curl_cmd[-2:] == ['--proxy', 'http://127.0.0.1:7893']


def test_github_fetcher_reads_https_proxy_env(monkeypatch):
    _clear_proxy_env(monkeypatch)
    monkeypatch.setenv('HTTPS_PROXY', 'http://127.0.0.1:1080')

    fetcher = GitHubFetcher()
    assert fetcher.proxy == 'http://127.0.0.1:1080'
    assert fetcher.curl_cmd[-2:] == ['--proxy', 'http://127.0.0.1:1080']


def test_github_fetcher_falls_back_to_http_proxy(monkeypatch):
    _clear_proxy_env(monkeypatch)
    monkeypatch.setenv('HTTP_PROXY', 'http://127.0.0.1:3128')

    fetcher = GitHubFetcher()
    assert fetcher.proxy == 'http://127.0.0.1:3128'
    assert fetcher.curl_cmd[-2:] == ['--proxy', 'http://127.0.0.1:3128']


def test_explicit_proxy_wins_over_env(monkeypatch):
    _clear_proxy_env(monkeypatch)
    monkeypatch.setenv('HTTPS_PROXY', 'http://127.0.0.1:1080')
    monkeypatch.setenv('HTTP_PROXY', 'http://127.0.0.1:3128')

    fetcher = GitHubFetcher(proxy='http://127.0.0.1:7893')
    assert fetcher.curl_cmd[-2:] == ['--proxy', 'http://127.0.0.1:7893']


def test_explicit_empty_proxy_forces_direct(monkeypatch):
    """显式空串必须压过环境变量：否则用户没法在设了代理的机器上强制直连。"""
    _clear_proxy_env(monkeypatch)
    monkeypatch.setenv('HTTPS_PROXY', 'http://127.0.0.1:1080')
    monkeypatch.setenv('HTTP_PROXY', 'http://127.0.0.1:3128')

    fetcher = GitHubFetcher(proxy='')
    assert fetcher.proxy == ''
    assert fetcher.curl_cmd == ['curl', '-s']


@pytest.mark.parametrize('proxy', [None, ''])
def test_setup_cron_omits_proxy_flag_without_proxy(monkeypatch, proxy):
    """None 与空串都直连；即使环境里有代理，cron 命令也不带 --proxy。"""
    _clear_proxy_env(monkeypatch)
    monkeypatch.setenv('HTTPS_PROXY', 'http://127.0.0.1:1080')

    lines = _install_cron(monkeypatch, proxy)

    assert lines == [
        f'# {schedule.CRON_NAME} - 每周一 03:00 更新微软拼音词库',
        _cron_line(''),
    ]
    assert '--proxy' not in lines[1]


def test_setup_cron_writes_explicit_proxy(monkeypatch):
    """显式代理要整行正确：引号闭合、``--proxy`` 与 ``#`` 之间恰好一个空格。"""
    _clear_proxy_env(monkeypatch)

    lines = _install_cron(monkeypatch, 'http://127.0.0.1:7893')

    assert lines[1] == _cron_line(' --proxy "http://127.0.0.1:7893"')
