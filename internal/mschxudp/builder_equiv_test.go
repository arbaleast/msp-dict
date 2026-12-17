package mschxudp

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// TestBuilderAliasOptimizationByteEquivalence locks the byte output of the
// expandVAliases memory optimization against the pre-optimization baseline.
// Every hash below is a literal captured from the verified pre-optimization
// build (commit deee5af) via the real CLI; the test never recomputes an
// expected value with the code under test.
func TestBuilderAliasOptimizationByteEquivalence(t *testing.T) {
	const (
		fresh = "微软探针乙\tju\t9000\n" +
			"微软探针丙\tlv\t9000\n" +
			"微软探针甲\tjv\t9000\n" +
			"微软探针决\tjve\t9000\n" +
			"微软探针卷\tjvan\t9000\n" +
			"微软探针语\tyv\t9000\n" +
			"微软探针有趣\tyouqv\t9000\n" +
			"微软探针屈居\tqvjv\t9000\n" +
			"微软探针丁\tju\t8000\n" +
			"微软探针丁\tjv\t8000\n" +
			"微软探针顺一\tjv\t7000\n" +
			"微软探针顺二\tjv\t6000\n" +
			"微软探针顺三\tjv\t5000\n"
		conflictFreq = "居\tju\t100\n局\tju\t90\n聚\tjv\t50\n巨\tjv\t40\n"
		conflictPos  = "居\tju\t1\n局\tju\t2\n聚\tjv\t1\n巨\tjv\t2\n"
		multiSrc     = "聚趣\tjuqu\t100\n局区\tjvqu\t100\n甲聚\tjuqu\t90\n乙局\tjvqu\t80\n"
		truncated    = "旧甲\tjv\t100\n旧乙\tjv\t99\n旧丙\tjv\t98\n旧丁\tjv\t97\n旧戊\tjv\t96\n" +
			"旧己\tjv\t95\n旧庚\tjv\t94\n旧辛\tjv\t93\n旧壬\tjv\t92\n低词频\tju\t1\n"
	)

	cases := []struct {
		name  string
		input string
		mode  RankMode
		alias bool
		want  string
	}{
		{"fresh_frequency", fresh, RankModeFrequency, false, "a9620a36ddaa23be58d6d8a54cb668dbd14e2d4314f2abe2ae2795787e04cdc3"},
		{"fresh_frequency_alias", fresh, RankModeFrequency, true, "9579914578b9822de087b565b72c1ebe9cbed1b125948a56c11a13725250f1e9"},
		{"fresh_position", fresh, RankModePosition, false, "70b02957e6e045c71d73ec5df30f9085f966a44420bf531e60fec3cd8108a3c4"},
		{"fresh_position_alias", fresh, RankModePosition, true, "70b02957e6e045c71d73ec5df30f9085f966a44420bf531e60fec3cd8108a3c4"},
		{"conflict_freq_frequency", conflictFreq, RankModeFrequency, false, "fa547c8950322ca1c5f4b54bb2dd36c6551ef3a885bfaaed30ed498736985078"},
		{"conflict_freq_frequency_alias", conflictFreq, RankModeFrequency, true, "ed4532594dae7ce5b4674ba68a1b3228c086db2f83af315bfb1db4845d684b63"},
		{"conflict_freq_position", conflictFreq, RankModePosition, false, "70b02957e6e045c71d73ec5df30f9085f966a44420bf531e60fec3cd8108a3c4"},
		{"conflict_freq_position_alias", conflictFreq, RankModePosition, true, "70b02957e6e045c71d73ec5df30f9085f966a44420bf531e60fec3cd8108a3c4"},
		{"conflict_pos_frequency", conflictPos, RankModeFrequency, false, "bd359f61be811772ee8acb632438ad5a4a974357f753bf2ddd457dfd371b0684"},
		{"conflict_pos_frequency_alias", conflictPos, RankModeFrequency, true, "1d010378de8f5b6143cbfca2ec9b7125e890af7d302510685bdb7846fedb4891"},
		{"conflict_pos_position", conflictPos, RankModePosition, false, "fa547c8950322ca1c5f4b54bb2dd36c6551ef3a885bfaaed30ed498736985078"},
		{"conflict_pos_position_alias", conflictPos, RankModePosition, true, "fa547c8950322ca1c5f4b54bb2dd36c6551ef3a885bfaaed30ed498736985078"},
		{"multisrc_frequency", multiSrc, RankModeFrequency, false, "6988560aad6a722215d61cf045461aba24b859706e489c7615607b868fb3ca55"},
		{"multisrc_frequency_alias", multiSrc, RankModeFrequency, true, "e8feb7a8018bacec6e0efeb8eba0e6e6c6bc18dfa209a1d3577e29965516812f"},
		{"multisrc_position", multiSrc, RankModePosition, false, "70b02957e6e045c71d73ec5df30f9085f966a44420bf531e60fec3cd8108a3c4"},
		{"multisrc_position_alias", multiSrc, RankModePosition, true, "70b02957e6e045c71d73ec5df30f9085f966a44420bf531e60fec3cd8108a3c4"},
		{"truncated_frequency", truncated, RankModeFrequency, false, "9c5260e3189888a4f129ec88ef925c283a2ad3c7c724f6a5358a61fb71513f67"},
		{"truncated_frequency_alias", truncated, RankModeFrequency, true, "9c5260e3189888a4f129ec88ef925c283a2ad3c7c724f6a5358a61fb71513f67"},
		{"truncated_position", truncated, RankModePosition, false, "26a5d8799f7cf7a20d5014aa1de11fe5cba69808884204321cfb55b7353c3fdc"},
		{"truncated_position_alias", truncated, RankModePosition, true, "5d4cef544caeabac6a0c86914ae53b8ef9ff0ce8d736c1a17fe1bf1e36344e4f"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, err := NewBuilder(1700000000, tc.mode)
			if err != nil {
				t.Fatal(err)
			}
			b.AliasV = tc.alias
			path := filepath.Join(t.TempDir(), "words.txt")
			if err := os.WriteFile(path, []byte(tc.input), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := b.AddFromTextFile(path, TextFilterOptions{ExtendedMaxWordUnits: 6, ExtendedMinWordUnits: 2}); err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(mustBuildChecked(b))
			if got := hex.EncodeToString(sum[:]); got != tc.want {
				t.Fatalf("sha256 = %s, want %s", got, tc.want)
			}
		})
	}
}
