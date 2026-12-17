package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/arbaleast/msp-dict/internal/format"
	"github.com/arbaleast/msp-dict/internal/mschxudp"
)

func mustBuildChecked(b *mschxudp.Builder) []byte {
	data, err := b.BuildChecked()
	if err != nil {
		panic(err)
	}
	return data
}

func TestCLISubcommandsInProcess(t *testing.T) {
	dir := t.TempDir()
	inTxt := filepath.Join(dir, "words.txt")
	datPath := filepath.Join(dir, "out.dat")
	manifestPath := filepath.Join(dir, "out.json")
	_ = os.WriteFile(inTxt, []byte("中国\tzhongguo\t100\n北京\tbeijing\t90\n"), 0o644)

	if code := cmdBuild([]string{"--profile", "lite", "--timestamp", "1700000000", "--with-canary", "--manifest", manifestPath, "-o", datPath, inTxt}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdBuild failed with code %d", code)
	}
	if code := cmdValidate([]string{"--json", datPath}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdValidate failed with code %d", code)
	}
	if code := cmdCheckCanary([]string{datPath, "--manifest", manifestPath, "--json"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdCheckCanary with mixed flags failed with code %d", code)
	}
	if code := cmdValidate([]string{datPath, "--json"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdValidate with mixed flags failed with code %d", code)
	}
	if code := cmdParse([]string{"-v", "-l", datPath}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdParse failed with code %d", code)
	}
	if code := cmdStats([]string{datPath}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdStats failed with code %d", code)
	}

	csvOut := filepath.Join(dir, "out.csv")
	if code := cmdExport([]string{"-f", "csv", "-o", csvOut, datPath}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdExport csv failed with code %d", code)
	}
	jsonOut := filepath.Join(dir, "out.json")
	if code := cmdExport([]string{"-f", "json", "-o", jsonOut, datPath}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdExport json failed with code %d", code)
	}
	txtOut := filepath.Join(dir, "out.txt")
	if code := cmdExport([]string{"-f", "txt", "-o", txtOut, datPath}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdExport txt failed with code %d", code)
	}

	if code := cmdAdd([]string{datPath, "上海", "-p", "shanghai", "-r", "1"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdAdd failed with code %d", code)
	}
	if code := cmdRemove([]string{datPath, "北京"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdRemove failed with code %d", code)
	}

	impTxt := filepath.Join(dir, "imp.txt")
	_ = os.WriteFile(impTxt, []byte("深圳\tshenzhen\n"), 0o644)
	if code := cmdImport([]string{datPath, impTxt}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdImport failed with code %d", code)
	}

	rimeOut := filepath.Join(dir, "dict.yaml")
	if code := cmdConvert([]string{"-f", "rime", datPath, rimeOut}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdConvert rime failed with code %d", code)
	}
	mspOut := filepath.Join(dir, "msp.txt")
	if code := cmdConvert([]string{"-f", "msp", rimeOut, mspOut}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdConvert msp failed with code %d", code)
	}

	if code := cmdMakeScaleSamples([]string{"--input", inTxt, "--output-dir", filepath.Join(dir, "samples")}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdMakeScaleSamples failed with code %d", code)
	}
	if code := cmdCrawl([]string{"sources"}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdCrawl sources failed with code %d", code)
	}
	scelFixture := filepath.Join("..", "..", "testdata", "valid_mock.scel")
	if code := cmdCrawl([]string{"scel", scelFixture, "-o", filepath.Join(dir, "scel.txt")}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("cmdCrawl scel with mixed flags failed with code %d", code)
	}
}

func TestCLISubprocessValidateExitCodes(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "msp-dict")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	goBin := "/usr/local/go/bin/go"
	if _, err := os.Stat(goBin); err != nil {
		goBin = "go"
	}
	buildCmd := exec.Command(goBin, "build", "-buildvcs=false", "-o", bin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build CLI binary: %v\n%s", err, string(out))
	}

	b, _ := mschxudp.NewBuilder(1700000000, mschxudp.RankModeFrequency)
	b.AddWord("中国", "zhongguo", 1, "base")
	good := mustBuildChecked(b)

	validPath := filepath.Join(dir, "valid.dat")
	_ = os.WriteFile(validPath, good, 0o644)

	fmtErrPath := filepath.Join(dir, "bad_magic.dat")
	_ = os.WriteFile(fmtErrPath, []byte("55AA8881notmschxudp"), 0o644)

	corruptPath := filepath.Join(dir, "corrupt.dat")
	_ = os.WriteFile(corruptPath, good[:len(good)-4], 0o644)

	contentErrPath := filepath.Join(dir, "pos0.dat")
	badPos := append([]byte(nil), good...)
	ps := binary.LittleEndian.Uint32(badPos[format.OffPhraseStart:])
	badPos[ps+6] = 0
	_ = os.WriteFile(contentErrPath, badPos, 0o644)

	cases := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"help", []string{"--help"}, 0},
		{"unknown_cmd", []string{"no-such-cmd"}, 2},
		{"validate_ok", []string{"validate", validPath}, 0},
		{"validate_json_ok", []string{"validate", "--json", validPath}, 0},
		{"validate_format_err", []string{"validate", fmtErrPath}, 2},
		{"validate_corruption", []string{"validate", corruptPath}, 3},
		{"validate_content_err", []string{"validate", contentErrPath}, 4},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command(bin, tc.args...)
			out, err := cmd.CombinedOutput()
			code := 0
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					code = exitErr.ExitCode()
				} else {
					t.Fatalf("exec failed: %v", err)
				}
			}
			if code != tc.wantCode {
				t.Errorf("exit code = %d, want %d\noutput:\n%s", code, tc.wantCode, string(out))
			}
			if strings.Contains(tc.name, "json") {
				var payload map[string]any
				if err := json.Unmarshal(out, &payload); err != nil {
					t.Errorf("invalid JSON output: %v\n%s", err, string(out))
				}
			}
		})
	}
}
