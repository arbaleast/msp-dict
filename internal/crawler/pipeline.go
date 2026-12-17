package crawler

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/arbaleast/msp-dict/internal/crawler/fetchers"
	"github.com/arbaleast/msp-dict/internal/format"
	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

// PipelineResult summarizes a crawl + update run.
type PipelineResult struct {
	FetchedCount    int
	ResolvedCount   int
	UnresolvedCount int
	ImportedCount   int
	SkippedCount    int
	Errors          []string
}

// Pipeline orchestrates fetching, pinyin resolution, and updating an existing DAT file.
type Pipeline struct {
	Client *http.Client
}

// NewPipeline creates a Pipeline.
func NewPipeline(client *http.Client) *Pipeline {
	return &Pipeline{Client: client}
}

// Fetch runs the specified sources (or all if sources is empty).
func (p *Pipeline) Fetch(sources []string, limit int) ([]fetchers.FetchedWord, []string) {
	reg := fetchers.Registry()
	if len(sources) == 0 {
		for name := range reg {
			sources = append(sources, name)
		}
	}
	var all []fetchers.FetchedWord
	var errs []string
	seen := make(map[string]struct{})

	for _, name := range sources {
		f, ok := reg[name]
		if !ok {
			errs = append(errs, fmt.Sprintf("未知数据源: %s", name))
			continue
		}
		words, err := f.Fetch(p.Client, limit)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", name, err))
			continue
		}
		for _, w := range words {
			if _, dup := seen[w.Word]; dup {
				continue
			}
			seen[w.Word] = struct{}{}
			all = append(all, w)
		}
	}
	return all, errs
}

// UpdateDAT fetches phrases, resolves pinyin, and appends valid entries to an existing mspinyinPath.
// Unresolved words are written to unresolvedPath if non-empty.
func (p *Pipeline) UpdateDAT(sources []string, limit int, mspinyinPath, unresolvedPath string) (PipelineResult, error) {
	var res PipelineResult
	if _, err := os.Stat(mspinyinPath); err != nil {
		return res, fmt.Errorf("目标词库不存在: %s（update 不会创建空词库，请先复制现有 .dat）", mspinyinPath)
	}

	fetched, errs := p.Fetch(sources, limit)
	res.FetchedCount = len(fetched)
	res.Errors = errs

	editor := mschxudp.NewEditor()
	if _, err := editor.Load(mspinyinPath, false); err != nil {
		return res, err
	}

	var needResolve []string
	ready := make(map[string]string)
	for _, fw := range fetched {
		if fw.Pinyin != "" {
			norm := format.NormalizePinyin(fw.Pinyin)
			if format.IsValidPinyin(norm) {
				ready[fw.Word] = norm
				continue
			}
		}
		needResolve = append(needResolve, fw.Word)
	}

	resolvedMap, unresolved := ResolvePinyin(needResolve, nil)
	for w, py := range resolvedMap {
		ready[w] = py
	}
	res.ResolvedCount = len(ready)
	res.UnresolvedCount = len(unresolved)

	if unresolvedPath != "" && len(unresolved) > 0 {
		if err := os.MkdirAll(filepath.Dir(unresolvedPath), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: 创建未解析词输出目录失败: %v\n", err)
		} else if err := os.WriteFile(unresolvedPath, []byte(strings.Join(unresolved, "\n")+"\n"), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: 写入未解析词失败: %v\n", err)
		}
	}

	for w, py := range ready {
		if editor.AddEntry(w, py, 1) {
			res.ImportedCount++
		} else {
			res.SkippedCount++
		}
	}
	if res.ImportedCount > 0 {
		if err := editor.Save(mspinyinPath); err != nil {
			return res, err
		}
	}
	return res, nil
}
