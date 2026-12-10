package mschxudp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEditorIndexIdempotencyAndOrder(t *testing.T) {
	ed := NewEditor()
	if ed.AddEntry("未加载", "weijiazai", 1) {
		t.Error("AddEntry on unloaded editor should return false")
	}
	if ed.RemoveEntry("未加载") {
		t.Error("RemoveEntry on unloaded editor should return false")
	}

	dir := t.TempDir()
	datPath := filepath.Join(dir, "edit.dat")
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("第一", "diyi", 100, "base")
	b.AddWord("第二", "diyi", 50, "base")
	b.AddWord("待删", "daishan", 10, "base")
	if err := b.Save(datPath); err != nil {
		t.Fatal(err)
	}

	if _, err := ed.Load(datPath, true); err != nil {
		t.Fatal(err)
	}
	if ed.AddEntry("第一", "diyi", 1) {
		t.Error("duplicate loaded entry should return false")
	}
	if !ed.AddEntry("第三", "diyi", 1) {
		t.Error("new entry should return true")
	}
	if ed.AddEntry("第三", "diyi", 1) {
		t.Error("duplicate pending entry should return false")
	}
	if !ed.RemoveEntry("待删") {
		t.Error("remove existing should return true")
	}
	if ed.RemoveEntry("待删") {
		t.Error("duplicate remove should return false")
	}
	if ed.RemoveEntry("不存在") {
		t.Error("remove missing should return false")
	}
	if _, ok := ed.FindByText("第三"); !ok {
		t.Error("FindByText should find pending add")
	}
	if st := ed.GetStats(); st.PendingAdd != 1 || st.PendingRemove != 1 {
		t.Fatalf("unexpected pending stats: %+v", st)
	}

	if err := ed.Save(""); err != nil {
		t.Fatal(err)
	}
	e1, _ := ed.FindByText("第一")
	e2, _ := ed.FindByText("第二")
	e3, _ := ed.FindByText("第三")
	if e1.Rank != 1 || e2.Rank != 2 || e3.Rank != 3 {
		t.Fatalf("homophone order broken: %d, %d, %d", e1.Rank, e2.Rank, e3.Rank)
	}
}

func TestEditor200kPerformance(t *testing.T) {
	dir := t.TempDir()
	datPath := filepath.Join(dir, "perf.dat")
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("初始", "chushi", 1, "base")
	_ = b.Save(datPath)

	ed := NewEditor()
	_, _ = ed.Load(datPath, false)

	start := time.Now()
	for i := 0; i < 200000; i++ {
		ed.AddEntry("词"+formatInt(i), "ci", 1)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("200k AddEntry exceeded 10s: %v", time.Since(start))
	}
}

func TestImporterFormatsAndErrors(t *testing.T) {
	dir := t.TempDir()
	datPath := filepath.Join(dir, "base.dat")
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("已有", "yiyou", 1, "base")
	_ = b.Save(datPath)

	ed := NewEditor()
	_, _ = ed.Load(datPath, false)
	imp := NewBatchImporter(ed)

	t.Run("txt_crlf_missing_pinyin_invalid_text", func(t *testing.T) {
		p := filepath.Join(dir, "in.txt")
		_ = os.WriteFile(p, []byte("中国\tzhongguo\r\n已有\tyiyou\r\n无拼音\r\n坏词\t123\r\n@@@\tbad\r\n"), 0o644)
		if got := DetectFormat(p); got != "tsv" {
			t.Errorf("DetectFormat = %q, want tsv", got)
		}
		added, skipped, errs, err := imp.ImportTXT(p)
		if err != nil {
			t.Fatal(err)
		}
		if added != 1 || skipped != 2 || errs != 2 {
			t.Fatalf("got added=%d skipped=%d errs=%d", added, skipped, errs)
		}
	})

	t.Run("csv_short_row_and_valid", func(t *testing.T) {
		p := filepath.Join(dir, "in.csv")
		_ = os.WriteFile(p, []byte("text,pinyin\n北京,beijing\n缺列\n"), 0o644)
		if got := DetectFormat(p); got != "csv" {
			t.Errorf("DetectFormat = %q, want csv", got)
		}
		added, skipped, errs, err := imp.ImportCSV(p, 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		if added != 1 || skipped != 0 || errs != 1 {
			t.Fatalf("got added=%d skipped=%d errs=%d", added, skipped, errs)
		}
	})

	t.Run("rime_headers_and_freq", func(t *testing.T) {
		p := filepath.Join(dir, "in.dict.yaml")
		_ = os.WriteFile(p, []byte("---\nname: test\n...\n# comment\n上海\tshanghai\t50\n"), 0o644)
		if got := DetectFormat(p); got != "rime" {
			t.Errorf("DetectFormat = %q, want rime", got)
		}
		added, skipped, errs, err := imp.ImportRime(p)
		if err != nil {
			t.Fatal(err)
		}
		if added != 1 || skipped != 0 || errs != 0 {
			t.Fatalf("got added=%d skipped=%d errs=%d", added, skipped, errs)
		}
	})

	t.Run("rime_yaml_5_boundary_cases", func(t *testing.T) {
		cases := []struct {
			name     string
			content  string
			wantErr  bool
			wantText []string
		}{
			{
				name:     "utf8_bom_header",
				content:  "\uFEFF---\nname: bom_dict\nversion: 1\n...\n苹果\tpingguo\n",
				wantText: []string{"苹果"},
			},
			{
				name:     "crlf_line_endings",
				content:  "---\r\nname: crlf_dict\r\n...\r\n香蕉\txiangjiao\r\n",
				wantText: []string{"香蕉"},
			},
			{
				name:     "plain_wordlist_no_yaml_header",
				content:  "第一条\tdiyitiao\n第二条\tdiertiao\n",
				wantText: []string{"第一条", "第二条"},
			},
			{
				name:    "unclosed_yaml_header_returns_error",
				content: "---\nname: broken\n词条\tcitiao\n",
				wantErr: true,
			},
			{
				name:     "triple_dash_after_body_does_not_swallow",
				content:  "---\nname: ok\n...\n前词\tqianci\n# comment\n---\n后词\thouci\n",
				wantText: []string{"前词", "后词"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				fp := filepath.Join(dir, tc.name+".dict.yaml")
				_ = os.WriteFile(fp, []byte(tc.content), 0o644)
				entries, err := ParseRimeDict(fp)
				if tc.wantErr {
					if err == nil {
						t.Fatalf("expected error for %s", tc.name)
					}
					return
				}
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if len(entries) != len(tc.wantText) {
					t.Fatalf("got %d entries (%+v), want %v", len(entries), entries, tc.wantText)
				}
				for i, w := range tc.wantText {
					if entries[i].Text != w {
						t.Errorf("entries[%d].Text = %q, want %q", i, entries[i].Text, w)
					}
				}
			})
		}
	})
}

func TestExporterAndConverterRoundtrip(t *testing.T) {
	dir := t.TempDir()
	datPath := filepath.Join(dir, "exp.dat")
	b, _ := NewBuilder(1700000000, RankModeFrequency)
	b.AddWord("中国", "zhongguo", 100, "base")
	b.AddWord("人工智能", "rengongzhineng", 90, "base")
	_ = b.Save(datPath)

	p := NewParser()
	_, _ = p.Load(datPath, true)
	exp := NewExporter(p)

	txtOut := filepath.Join(dir, "out.txt")
	csvOut := filepath.Join(dir, "out.csv")
	jsonOut := filepath.Join(dir, "out.json")
	if n, err := exp.ExportTXT(txtOut); err != nil || n != 2 {
		t.Fatalf("ExportTXT: n=%d err=%v", n, err)
	}
	if n, err := exp.ExportCSV(csvOut); err != nil || n != 2 {
		t.Fatalf("ExportCSV: n=%d err=%v", n, err)
	}
	if n, err := exp.ExportJSON(jsonOut); err != nil || n != 2 {
		t.Fatalf("ExportJSON: n=%d err=%v", n, err)
	}
	rawJSON, _ := os.ReadFile(jsonOut)
	var arr []map[string]any
	if err := json.Unmarshal(rawJSON, &arr); err != nil || len(arr) != 2 {
		t.Fatalf("invalid exported JSON: %v", err)
	}
	if st := exp.GetStats(); st.TotalEntries != 2 || st.DoubleChar != 1 || st.QuadChar != 1 {
		t.Fatalf("unexpected ExportStats: %+v", st)
	}

	conv := NewBidirectionalConverter()
	rimeOut := filepath.Join(dir, "out.dict.yaml")
	if n, err := conv.MSPToRime(datPath, rimeOut, true); err != nil || n != 2 {
		t.Fatalf("MSPToRime: n=%d err=%v", n, err)
	}
	mspTxt := filepath.Join(dir, "msp.txt")
	res, err := conv.RimeToMSP(rimeOut, mspTxt)
	if err != nil || res.Total != 2 {
		t.Fatalf("RimeToMSP roundtrip: res=%+v err=%v", res, err)
	}

	// Verify unresolved word is NOT given fake 'xx' pinyin
	rimeUnres := filepath.Join(dir, "unres.txt")
	_ = os.WriteFile(rimeUnres, []byte("生僻未收录词XYZ\n中国\n"), 0o644)
	res2, err := conv.RimeToMSP(rimeUnres, mspTxt)
	if err != nil || res2.Total != 1 || res2.Unresolved != 1 || res2.AutoPinyin != 1 {
		t.Fatalf("unexpected unresolved result: %+v, err=%v", res2, err)
	}
	outBytes, _ := os.ReadFile(mspTxt)
	if strings.Contains(string(outBytes), "生僻未收录词XYZ") {
		t.Errorf("unresolved word must not appear in output")
	}
}
