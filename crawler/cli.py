#!/usr/bin/env python3
"""
MSPinyin 词库爬虫 CLI

Usage:
    python -m crawler.cli fetch       # 抓取新词（不导入）
    python -m crawler.cli update      # 抓取 + 导入到词库
    python -m crawler.cli stats      # 显示数据源统计

数据源（6个，无需代理）:
  - GitHub Trending（热门项目名）
  - Wikipedia 中文（百科词条）
  - Bilibili 热榜（热搜词）
  - Moegirl 萌娘百科（ACG词条）
  - Wikidata 实体标签（中文实体名）
  - Zhihu 热榜（知乎热词）
"""

import argparse
import sys
import os
import tempfile
from pathlib import Path

# 添加项目根目录到路径
project_root = Path(__file__).parent.parent
sys.path.insert(0, str(project_root))

from crawler.fetchers import (
    GitHubFetcher, WikipediaFetcher, BilibiliFetcher,
    MoegirlFetcher, WikidataFetcher, ZhihuFetcher,
)
from crawler.pipeline import Pipeline, save_words, load_existing_words

TOTAL_SOURCES = 6


def cmd_fetch(args):
    """抓取新词（不导入）"""
    print("[CLI] Fetching words from data sources...")
    print("=" * 50)

    sources = {}
    index = 1

    # GitHub Trending
    if args.github or args.all:
        print(f"\n[{index}/{TOTAL_SOURCES}] Fetching GitHub Trending...")
        fetcher = GitHubFetcher(proxy=args.proxy)
        projects = fetcher.fetch_all_languages()
        sources['github'] = projects
        print(f"      Got {len(projects)} project names")
        index += 1

    # Wikipedia
    if args.wikipedia or args.all:
        print(f"\n[{index}/{TOTAL_SOURCES}] Fetching Wikipedia Most Visited...")
        fetcher = WikipediaFetcher(proxy=args.proxy)
        titles = fetcher.fetch(limit=args.limit)
        sources['wikipedia'] = titles
        print(f"      Got {len(titles)} article titles")
        index += 1

    # Bilibili
    if args.bilibili or args.all:
        print(f"\n[{index}/{TOTAL_SOURCES}] Fetching Bilibili Hot Keywords...")
        fetcher = BilibiliFetcher(proxy=args.proxy)
        keywords = fetcher.fetch(limit=args.limit)
        keywords2 = fetcher.fetch_trending()
        sources['bilibili'] = list(set(keywords + keywords2))
        print(f"      Got {len(sources['bilibili'])} keywords")
        index += 1

    # Moegirl Wiki
    if args.moegirl or args.all:
        print(f"\n[{index}/{TOTAL_SOURCES}] Fetching Moegirl Wiki...")
        fetcher = MoegirlFetcher(proxy=args.proxy)
        titles = fetcher.fetch(limit=args.limit)
        sources['moegirl'] = titles
        print(f"      Got {len(titles)} article titles")
        index += 1

    # Wikidata
    if args.wikidata or args.all:
        print(f"\n[{index}/{TOTAL_SOURCES}] Fetching Wikidata...")
        fetcher = WikidataFetcher(proxy=args.proxy)
        labels = fetcher.fetch(limit=args.limit)
        sources['wikidata'] = labels
        print(f"      Got {len(labels)} entity labels")
        index += 1

    # Zhihu
    if args.zhihu or args.all:
        print(f"\n[{index}/{TOTAL_SOURCES}] Fetching Zhihu Hot Keywords...")
        fetcher = ZhihuFetcher(proxy=args.proxy)
        keywords = fetcher.fetch(limit=args.limit)
        search_hot = fetcher.fetch_search_hot()
        sources['zhihu'] = list(set(keywords + search_hot))
        print(f"      Got {len(sources['zhihu'])} keywords")
        index += 1

    if not sources:
        print("[CLI] No data source selected. Use --all or specify sources.")
        return 1

    # 处理词条
    print("\n[Pipeline] Processing words...")
    pipeline = Pipeline()

    # 加载已有词库（如果有）
    existing_words = set()
    if args.existing:
        existing_words = load_existing_words(args.existing)
        print(f"      Loaded {len(existing_words)} existing words from {args.existing}")

    result = pipeline.process(sources, existing_words)
    pipeline.print_stats()

    # 保存结果
    output_file = args.output or 'new_words.txt'
    meta_path = save_words(result, output_file, sources)
    print(f"\n[CLI] Saved {len(result)} words to {output_file}")
    print(f"[CLI] 溯源元数据: {meta_path}")

    return 0


def cmd_update(args):
    """抓取并导入到词库"""
    if not args.mspinyin:
        print("[CLI] Error: --mspinyin required for update command")
        return 1

    # 先抓取
    print("[CLI] Step 1: Fetching new words...")
    print("=" * 50)

    # 临时保存抓取结果（用 tempfile 避免并发冲突与残留）
    temp_handle = tempfile.NamedTemporaryFile(
        mode='w', suffix='.txt', prefix='mspinyin_fetch_', delete=False, encoding='utf-8')
    temp_output = temp_handle.name
    temp_handle.close()

    try:
        # 修改参数，设置临时输出
        class FetchArgs:
            github = args.github or args.all
            wikipedia = args.wikipedia or args.all
            bilibili = args.bilibili or args.all
            moegirl = args.moegirl or args.all
            wikidata = args.wikidata or args.all
            zhihu = args.zhihu or args.all
            all = args.all
            proxy = args.proxy
            limit = args.limit
            existing = args.existing
            output = temp_output

        fetch_args = FetchArgs()
        result = cmd_fetch(fetch_args)

        if result != 0:
            print("[CLI] Fetch failed, aborting update.")
            return result

        from crawler.importer import BatchImporter
        # 编辑器实现在 src/editor.py（crawler.importer 只做转导出）
        from src.editor import MSPinyinEditor
        from crawler.pinyin_resolver import pypinyin_available, resolve_pinyin

        # 采集结果是纯词条，必须先补全拼音才能写入 mschxudp 记录
        print("\n[CLI] Step 2: Resolving pinyin...")
        print("=" * 50)
        words = []
        with open(temp_output, 'r', encoding='utf-8') as f:
            for line in f:
                word = line.strip()
                if word:
                    words.append(word)

        resolved, unresolved = resolve_pinyin(words)
        if not pypinyin_available():
            print("[CLI] pypinyin 未安装，无法自动补全拼音。")
            print("      安装: pip install \"msp-dict[crawler]\"")
        print(f"  待补全词条: {len(words)}")
        print(f"  补全成功:   {len(resolved)}")
        print(f"  无法补全:   {len(unresolved)}")

        # 重写临时文件为「词条\t拼音」，供 BatchImporter 读取
        with open(temp_output, 'w', encoding='utf-8') as f:
            for word, pinyin in resolved.items():
                f.write(f"{word}\t{pinyin}\n")

        # 无法补全拼音的词条单独落盘，绝不塞空拼音进词库
        unresolved_path = Path(args.mspinyin).parent / 'unresolved.txt'
        if unresolved:
            with open(unresolved_path, 'w', encoding='utf-8') as f:
                for word in unresolved:
                    f.write(f"{word}\n")
            print(f"  未解析词条已写入: {unresolved_path}")
        elif unresolved_path.exists():
            unresolved_path.unlink()

        print("\n[CLI] Step 3: Importing to 词库...")
        print("=" * 50)

        # 加载词库编辑器
        editor = MSPinyinEditor()
        editor.load(args.mspinyin)

        print(f"Current word count: {editor.get_entry_count()}")

        # 导入新词
        importer = BatchImporter(editor)
        imported, skipped, errors = importer.import_txt(temp_output)

        stats = importer.get_stats()
        print(f"\nImport results:")
        print(f"  Imported: {stats['imported']}")
        print(f"  Skipped:  {stats['skipped']}")
        print(f"  Errors:   {stats['errors']}")
        for reason, count in sorted(stats.get('error_reasons', {}).items()):
            print(f"    - {reason}: {count}")
        for message in importer.error_messages[:10]:
            print(f"    ! {message}")
        if len(importer.error_messages) > 10:
            print(f"    ... 其余 {len(importer.error_messages) - 10} 条错误未显示")

        if stats['imported'] > 0:
            # 保存
            editor.save(args.mspinyin)
            print(f"\n[CLI] Updated 词库: {args.mspinyin}")
            print(f"New word count: {editor.get_entry_count()}")

        return 0
    finally:
        # 无论成功失败都清理临时文件
        if os.path.exists(temp_output):
            os.remove(temp_output)



def cmd_stats(args):
    """显示数据源统计"""
    print("[CLI] Data Source Statistics")
    print("=" * 50)

    stats_info = []

    # GitHub
    if args.github or args.all:
        print("\n[GitHub Trending]")
        print("  URL: https://github.com/trending")
        print("  Languages: python, go, javascript, typescript, java, rust")
        fetcher = GitHubFetcher(proxy=args.proxy)
        projects = fetcher.fetch_all_languages()
        print(f"  Current count: {len(projects)}")
        stats_info.append(('GitHub', len(projects)))

    # Wikipedia
    if args.wikipedia or args.all:
        print("\n[Wikipedia Most Visited]")
        print("  API: zh.wikipedia.org/w/api.php")
        fetcher = WikipediaFetcher(proxy=args.proxy)
        titles = fetcher.fetch(limit=100)
        print(f"  Current count: {len(titles)}")
        stats_info.append(('Wikipedia', len(titles)))

    # Bilibili
    if args.bilibili or args.all:
        print("\n[Bilibili Hot Keywords]")
        print("  APIs: search/hot, ranking/v2")
        fetcher = BilibiliFetcher(proxy=args.proxy)
        keywords = fetcher.fetch(limit=50)
        keywords2 = fetcher.fetch_trending()
        total = len(set(keywords + keywords2))
        print(f"  Current count: {total}")
        stats_info.append(('Bilibili', total))

    # Moegirl Wiki
    if args.moegirl or args.all:
        print("\n[Moegirl Wiki]")
        print("  API: zh.moegirl.org.cn/api.php")
        fetcher = MoegirlFetcher(proxy=args.proxy)
        titles = fetcher.fetch(limit=100)
        print(f"  Current count: {len(titles)}")
        stats_info.append(('Moegirl', len(titles)))

    # Wikidata
    if args.wikidata or args.all:
        print("\n[Wikidata]")
        print("  API: www.wikidata.org/w/api.php")
        fetcher = WikidataFetcher(proxy=args.proxy)
        labels = fetcher.fetch(limit=100)
        print(f"  Current count: {len(labels)}")
        stats_info.append(('Wikidata', len(labels)))

    # Zhihu
    if args.zhihu or args.all:
        print("\n[Zhihu Hot Keywords]")
        print("  APIs: topstory/hot-lists, explore/guest/top-search")
        fetcher = ZhihuFetcher(proxy=args.proxy)
        keywords = fetcher.fetch(limit=100)
        search_hot = fetcher.fetch_search_hot()
        total = len(set(keywords + search_hot))
        print(f"  Current count: {total}")
        stats_info.append(('Zhihu', total))

    if not stats_info:
        print("\nNo data source selected.")
        return 1

    print("\n" + "=" * 50)
    print("Summary:")
    total = sum(s[1] for s in stats_info)
    for name, count in stats_info:
        print(f"  {name}: {count}")
    print(f"  Total: {total}")

    return 0


def main():
    parser = argparse.ArgumentParser(
        description='MSPinyin 词库爬虫 - 从多数据源抓取新词',
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="""
Examples:
  # 抓取所有数据源（6个）
  python -m crawler.cli fetch --all

  # 只抓取萌娘百科和Wikidata
  python -m crawler.cli fetch --moegirl --wikidata

  # 抓取并导入到词库
  python -m crawler.cli update --all --mspinyin user_dict.dat

  # 显示数据源统计
  python -m crawler.cli stats --all
"""
    )

    subparsers = parser.add_subparsers(dest='command', help='子命令')

    # fetch 命令
    fetch_parser = subparsers.add_parser('fetch', help='抓取新词（不导入）')
    fetch_parser.add_argument('--all', '-a', action='store_true', help='抓取所有数据源')
    fetch_parser.add_argument('--github', action='store_true', help='抓取 GitHub Trending')
    fetch_parser.add_argument('--wikipedia', action='store_true', help='抓取维基百科')
    fetch_parser.add_argument('--bilibili', action='store_true', help='抓取B站热词')
    fetch_parser.add_argument('--moegirl', action='store_true', help='抓取萌娘百科词条')
    fetch_parser.add_argument('--wikidata', action='store_true', help='抓取 Wikidata 中文标签')
    fetch_parser.add_argument('--zhihu', action='store_true', help='抓取知乎热词')
    fetch_parser.add_argument('--proxy', default=None,
                              help='代理地址（不传则读 HTTPS_PROXY/HTTP_PROXY；传空串强制直连）')
    fetch_parser.add_argument('--limit', type=int, default=100, help='每个数据源抓取数量')
    fetch_parser.add_argument('--existing', help='已有词库文件（用于去重）')
    fetch_parser.add_argument('--output', '-o', help='输出文件路径')

    # update 命令
    update_parser = subparsers.add_parser('update', help='抓取并导入词库')
    update_parser.add_argument('--all', '-a', action='store_true', help='抓取所有数据源')
    update_parser.add_argument('--github', action='store_true', help='抓取 GitHub Trending')
    update_parser.add_argument('--wikipedia', action='store_true', help='抓取维基百科')
    update_parser.add_argument('--bilibili', action='store_true', help='抓取B站热词')
    update_parser.add_argument('--moegirl', action='store_true', help='抓取萌娘百科词条')
    update_parser.add_argument('--wikidata', action='store_true', help='抓取 Wikidata 中文标签')
    update_parser.add_argument('--zhihu', action='store_true', help='抓取知乎热词')
    update_parser.add_argument('--proxy', default=None,
                               help='代理地址（不传则读 HTTPS_PROXY/HTTP_PROXY；传空串强制直连）')
    update_parser.add_argument('--limit', type=int, default=100, help='每个数据源抓取数量')
    update_parser.add_argument('--mspinyin', required=True, help='微软拼音词库文件路径')
    update_parser.add_argument('--existing', help='已有词库文件（用于去重）')

    # stats 命令
    stats_parser = subparsers.add_parser('stats', help='显示数据源统计')
    stats_parser.add_argument('--all', '-a', action='store_true', help='所有数据源')
    stats_parser.add_argument('--github', action='store_true', help='GitHub Trending')
    stats_parser.add_argument('--wikipedia', action='store_true', help='维基百科')
    stats_parser.add_argument('--bilibili', action='store_true', help='B站热词')
    stats_parser.add_argument('--moegirl', action='store_true', help='萌娘百科词条')
    stats_parser.add_argument('--wikidata', action='store_true', help='Wikidata 中文标签')
    stats_parser.add_argument('--zhihu', action='store_true', help='知乎热词')
    stats_parser.add_argument('--proxy', default=None,
                              help='代理地址（不传则读 HTTPS_PROXY/HTTP_PROXY；传空串强制直连）')

    args = parser.parse_args()

    if args.command == 'fetch':
        return cmd_fetch(args)
    elif args.command == 'update':
        return cmd_update(args)
    elif args.command == 'stats':
        return cmd_stats(args)
    else:
        parser.print_help()
        return 0


if __name__ == '__main__':
    sys.exit(main())
