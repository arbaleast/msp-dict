package mschxudp

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/arbaleast/msp-dict/internal/format"
)

// TestValidateBytesParity locks the Validate(file) -> ValidateBytes(data, path)
// contract: identical report fields and exit codes for representative inputs.
func TestValidateBytesParity(t *testing.T) {
	dir := t.TempDir()
	b, err := NewBuilder(1700000000, RankModeFrequency)
	if err != nil {
		t.Fatal(err)
	}
	b.AddWord("中国", "zhongguo", 1, "base")
	good := mustBuildChecked(b)

	badMagic := append([]byte(nil), good...)
	copy(badMagic[0:8], []byte("BADMAGIC"))
	badReserved := append([]byte(nil), good...)
	badReserved[0x28] = 1
	truncated := append([]byte(nil), good[:len(good)-4]...)
	badEntryReserved := append([]byte(nil), good...)
	ps := int(binary.LittleEndian.Uint32(badEntryReserved[format.OffPhraseStart:]))
	badEntryReserved[ps+8] = 1
	zeroPos := append([]byte(nil), good...)
	ps = int(binary.LittleEndian.Uint32(zeroPos[format.OffPhraseStart:]))
	zeroPos[ps+6] = 0

	cases := []struct {
		name string
		data []byte
		code int
	}{
		{name: "good", data: good, code: 0},
		{name: "bad_magic_format", data: badMagic, code: 2},
		{name: "dirty_reserved_format", data: badReserved, code: 2},
		{name: "too_small_format", data: []byte("mschx"), code: 2},
		{name: "truncated_corruption", data: truncated, code: 3},
		{name: "dirty_entry_reserved_corruption", data: badEntryReserved, code: 3},
		{name: "zero_position_content", data: zeroPos, code: 4},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(dir, tc.name+".dat")
			if err := os.WriteFile(path, tc.data, 0o644); err != nil {
				t.Fatal(err)
			}
			v := NewDatValidator(1700000000)
			fromFile := v.Validate(path)
			fromBytes := v.ValidateBytes(tc.data, path)
			if got := fromBytes.ExitCode(); got != tc.code {
				t.Fatalf("ValidateBytes().ExitCode() = %d, want %d\n%s", got, tc.code, fromBytes.FormatText(5))
			}
			if fromFile.Path != fromBytes.Path || fromFile.FileSize != fromBytes.FileSize ||
				fromFile.ExitCode() != fromBytes.ExitCode() {
				t.Fatalf("Validate/ValidateBytes differ: path=%q/%q size=%d/%d code=%d/%d",
					fromFile.Path, fromBytes.Path, fromFile.FileSize, fromBytes.FileSize,
					fromFile.ExitCode(), fromBytes.ExitCode())
			}
			a, _ := json.Marshal(fromFile)
			bb, _ := json.Marshal(fromBytes)
			if string(a) != string(bb) {
				t.Fatalf("report JSON differs:\nValidate:      %s\nValidateBytes: %s", a, bb)
			}
		})
	}
}

func TestValidateMissingFileKeepsReportShape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.dat")
	rep := NewDatValidator(UseCurrentTime).Validate(path)
	if rep.Path != path || rep.FileSize != 0 || rep.ExitCode() != 2 {
		t.Fatalf("missing report = %+q size=%d code=%d", rep.Path, rep.FileSize, rep.ExitCode())
	}
	if len(rep.Issues) != 1 || rep.Issues[0].Code != "missing_file" {
		t.Fatalf("issues = %+v, want single missing_file", rep.Issues)
	}
}

func TestUseCurrentTimeEquivalentToZero(t *testing.T) {
	before := time.Now().Unix()
	dv := NewDatValidator(UseCurrentTime)
	cv := NewCanaryChecker(UseCurrentTime)
	after := time.Now().Unix()
	if dv.Now < before || dv.Now > after || cv.Now < before || cv.Now > after {
		t.Fatalf("UseCurrentTime not mapped to now: validator=%d canary=%d range=[%d,%d]",
			dv.Now, cv.Now, before, after)
	}
	zeroDV := NewDatValidator(0)
	zeroCV := NewCanaryChecker(0)
	if zeroDV.Now < before || zeroDV.Now > after || zeroCV.Now < before || zeroCV.Now > after {
		t.Fatalf("0 not mapped to now: validator=%d canary=%d range=[%d,%d]",
			zeroDV.Now, zeroCV.Now, before, after)
	}
}
