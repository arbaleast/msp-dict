package crawler

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/arbaleast/msp-dict/internal/format"
)

func buildMinimalScel(magic []byte, pyTable []string, groups []struct {
	indices []uint16
	words   []string
}) []byte {
	var buf bytes.Buffer
	header := make([]byte, scelOffsetPyTable)
	copy(header[0:], magic)
	binary.LittleEndian.PutUint32(header[scelOffsetDictLen:], uint32(len(groups)))
	binary.LittleEndian.PutUint32(header[scelOffsetPyCount:], uint32(len(pyTable)))
	copy(header[scelOffsetName:], format.EncodeUTF16LE("测试词库\x00"))
	buf.Write(header)

	for idx, py := range pyTable {
		enc := format.EncodeUTF16LE(py)
		var hdr [4]byte
		binary.LittleEndian.PutUint16(hdr[0:], uint16(idx))
		binary.LittleEndian.PutUint16(hdr[2:], uint16(len(enc)))
		buf.Write(hdr[:])
		buf.Write(enc)
	}

	for _, g := range groups {
		var gh [4]byte
		binary.LittleEndian.PutUint16(gh[0:], uint16(len(g.words)))
		binary.LittleEndian.PutUint16(gh[2:], uint16(len(g.indices)*2))
		buf.Write(gh[:])
		for _, idx := range g.indices {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], idx)
			buf.Write(b[:])
		}
		for _, w := range g.words {
			enc := format.EncodeUTF16LE(w)
			var wh [2]byte
			binary.LittleEndian.PutUint16(wh[:], uint16(len(enc)))
			buf.Write(wh[:])
			buf.Write(enc)
			buf.Write(make([]byte, scelWordTrailerSize))
		}
	}
	return buf.Bytes()
}

func TestScelParserValidAndFixture(t *testing.T) {
	t.Run("real_fixture", func(t *testing.T) {
		fixture := filepath.Join("..", "..", "testdata", "valid_mock.scel")
		sp := NewScelParser()
		cnt, err := sp.Load(fixture)
		if err != nil || cnt == 0 {
			t.Fatalf("Load fixture failed: cnt=%d err=%v", cnt, err)
		}
	})

	t.Run("minimal_dcs_and_legacy_magic", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			magic []byte
		}{
			{"dcs", []byte{0x40, 0x15, 0x00, 0x00, 'D', 'C', 'S', 0x01}},
			{"legacy", []byte{0x40, 0x00, 0x00, 0x00}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				raw := buildMinimalScel(tc.magic, []string{"zhong", "guo"}, []struct {
					indices []uint16
					words   []string
				}{
					{indices: []uint16{0, 1}, words: []string{"中国", "中国"}}, // duplicate deduped
				})
				sp := NewScelParser()
				entries, err := sp.ParseBytes(raw)
				if err != nil {
					t.Fatalf("ParseBytes failed: %v", err)
				}
				if sp.Name != "测试词库" {
					t.Errorf("Name = %q, want 测试词库", sp.Name)
				}
				if len(entries) != 1 || entries[0].Word != "中国" || entries[0].Pinyin != "zhong'guo" {
					t.Fatalf("unexpected entries: %+v", entries)
				}
			})
		}
	})
}

func TestScelParserMalformedInputsNoPanic(t *testing.T) {
	valid := buildMinimalScel([]byte{0x40, 0x15, 0x00, 0x00, 'D', 'C', 'S', 0x01}, []string{"zhong"}, []struct {
		indices []uint16
		words   []string
	}{{indices: []uint16{0}, words: []string{"中"}}})

	cases := []struct {
		name string
		data []byte
	}{
		{"too_short", []byte("short")},
		{"bad_magic", make([]byte, 0x1600)},
		{"dict_len_overflow", func() []byte {
			c := append([]byte(nil), valid...)
			binary.LittleEndian.PutUint32(c[scelOffsetDictLen:], scelMaxDictLen+1)
			return c
		}()},
		{"py_count_overflow", func() []byte {
			c := append([]byte(nil), valid...)
			binary.LittleEndian.PutUint32(c[scelOffsetPyCount:], scelMaxPyCount+1)
			return c
		}()},
		{"truncated_py_table", valid[:scelOffsetPyTable+2]},
		{"truncated_phrase_area", valid[:len(valid)-5]},
		{"invalid_syllable_index", func() []byte {
			return buildMinimalScel([]byte{0x40, 0x15, 0x00, 0x00, 'D', 'C', 'S', 0x01}, []string{"a"}, []struct {
				indices []uint16
				words   []string
			}{{indices: []uint16{9999}, words: []string{"词"}}})
		}()},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sp := NewScelParser()
			if _, err := sp.ParseBytes(tc.data); err == nil {
				t.Errorf("expected error for %s", tc.name)
			}
		})
	}
}

type mockScelRT func(*http.Request) (*http.Response, error)

func (f mockScelRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestScelDownloaderOffline(t *testing.T) {
	valid := buildMinimalScel([]byte{0x40, 0x15, 0x00, 0x00, 'D', 'C', 'S', 0x01}, []string{"a"}, nil)

	t.Run("success", func(t *testing.T) {
		dir := t.TempDir()
		dl := NewScelDownloader("cookie=1")
		dl.Client = &http.Client{Transport: mockScelRT(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Cookie") != "cookie=1" {
				t.Errorf("expected Cookie header")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(valid))}, nil
		})}
		dst, err := dl.DownloadByID("123", "test/name", dir)
		if err != nil {
			t.Fatalf("DownloadByID failed: %v", err)
		}
		if _, err := os.Stat(dst); err != nil {
			t.Fatalf("downloaded file missing: %v", err)
		}
	})

	t.Run("invalid_magic_rejected", func(t *testing.T) {
		dl := NewScelDownloader("")
		dl.Client = &http.Client{Transport: mockScelRT(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader([]byte("<html>login</html>")))}, nil
		})}
		if _, err := dl.DownloadByID("123", "", t.TempDir()); err == nil {
			t.Fatal("expected error for non-scel response")
		}
	})

	t.Run("http_500", func(t *testing.T) {
		dl := NewScelDownloader("")
		dl.Client = &http.Client{Transport: mockScelRT(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 500, Body: io.NopCloser(bytes.NewReader(nil))}, nil
		})}
		if _, err := dl.DownloadByID("123", "", t.TempDir()); err == nil {
			t.Fatal("expected error for HTTP 500")
		}
	})
}
