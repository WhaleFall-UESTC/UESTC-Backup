package backup

import (
	"bytes"
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fileSpec 是一个待打包文件的名字和内容
type fileSpec struct{ name, content string }

// randBytes 生成 n 个确定的伪随机字节，代表压不动的数据
func randBytes(n int) []byte {
	data := make([]byte, n)
	rand.New(rand.NewSource(1)).Read(data)
	return data
}

// textBytes 生成 n 字节高度重复的文本，代表压得动的数据
func textBytes(n int) []byte {
	unit := "the quick brown fox jumps over the lazy dog "
	return []byte(strings.Repeat(unit, n/len(unit)+1))[:n]
}

// packSpans 把 specs 打成不压缩归档，返回归档路径和各文件数据区的位置
func packSpans(t *testing.T, root string, specs []fileSpec) (string, []dataSpan) {
	t.Helper()
	writeFiles(t, root, specs)
	raw := filepath.Join(t.TempDir(), "raw.dbkp")
	_, _, spans, err := packRaw(context.Background(), raw, root, fileEntries(specs), PackOptions{})
	if err != nil {
		t.Fatalf("Setup failed: packRaw() error = %v", err)
	}
	return raw, spans
}

// fileEntries 按名字和内容拼出一组文件记录，顺序同 specs
func fileEntries(specs []fileSpec) []Entry {
	entries := make([]Entry, len(specs))
	for i, s := range specs {
		entries[i] = Entry{Path: s.name, Kind: KindFile, Size: int64(len(s.content)), Mode: 0o644}
	}
	return entries
}

// writeFiles 把 specs 写进 root
func writeFiles(t *testing.T, root string, specs []fileSpec) {
	t.Helper()
	for _, s := range specs {
		writeFile(t, filepath.Join(root, s.name), s.content)
	}
}

// TestWorthCompressing 试压预判的决策：压不动的返回 false 让压缩阶段整个跳过，
// 压得动的返回 true；估算按文件大小加权，大小悬殊时小文件翻不了盘
func TestWorthCompressing(t *testing.T) {
	tests := []struct {
		name  string
		specs []fileSpec
		want  bool
	}{
		{"压不动的文件", []fileSpec{{"video.bin", string(randBytes(3 << 20))}}, false},
		{"压得动的文件", []fileSpec{{"text.bin", string(textBytes(3 << 20))}}, true},
		{"大的压不动小的压得动", []fileSpec{
			{"video.bin", string(randBytes(8 << 20))},
			{"notes.txt", string(textBytes(64 << 10))},
		}, false},
		{"大的压得动小的压不动", []fileSpec{
			{"text.bin", string(textBytes(8 << 20))},
			{"video.bin", string(randBytes(64 << 10))},
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, spans := packSpans(t, t.TempDir(), tt.specs)
			worth, err := worthCompressing(context.Background(), AlgorithmLZ77, raw, spans)
			if err != nil {
				t.Fatalf("worthCompressing() error = %v", err)
			}
			if worth != tt.want {
				t.Fatalf("worthCompressing() = %v, want %v", worth, tt.want)
			}
		})
	}
}

// TestWorthCompressingEmptyArchive 归档里只有目录时没有数据区可抽，照常走压缩阶段
func TestWorthCompressingEmptyArchive(t *testing.T) {
	src := t.TempDir()
	raw := filepath.Join(t.TempDir(), "raw.dbkp")
	_, _, spans, err := packRaw(context.Background(), raw, src, []Entry{{Path: "docs", Kind: KindDir}}, PackOptions{})
	if err != nil {
		t.Fatalf("Setup failed: packRaw() error = %v", err)
	}
	worth, err := worthCompressing(context.Background(), AlgorithmLZ77, raw, spans)
	if err != nil {
		t.Fatalf("worthCompressing() error = %v", err)
	}
	if worth {
		t.Fatalf("worthCompressing() = true, want false")
	}
}

// TestWorthCompressingCanceled 取消要原样往上抛，不能吞掉当成"压得动"
func TestWorthCompressingCanceled(t *testing.T) {
	raw, spans := packSpans(t, t.TempDir(), []fileSpec{{"video.bin", string(randBytes(3 << 20))}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := worthCompressing(ctx, AlgorithmLZ77, raw, spans); err == nil {
		t.Fatalf("worthCompressing(canceled) error = nil, want canceled")
	}
}

// TestWorthCompressingUnreadableSpan 抽样读不出来时不算致命错误，按压得动处理，
// 让压缩阶段照常跑，最后还有比大小这道兜底
func TestWorthCompressingUnreadableSpan(t *testing.T) {
	raw, _ := packSpans(t, t.TempDir(), []fileSpec{{"a.bin", string(randBytes(1 << 20))}})
	worth, err := worthCompressing(context.Background(), AlgorithmLZ77, raw, []dataSpan{{offset: 1 << 40, size: 4096}})
	if err != nil {
		t.Fatalf("worthCompressing() error = %v, want nil", err)
	}
	if worth {
		t.Fatalf("worthCompressing() = true, want false")
	}
}

// TestSpansExcludeSkipped 打包时跳过的文件没有数据区，span 指到的字节必须是那条记录的内容
func TestSpansExcludeSkipped(t *testing.T) {
	content := textBytes(4 << 10)
	specs := []fileSpec{{"present.txt", string(content)}}
	src := t.TempDir()
	writeFiles(t, src, specs)
	entries := append([]Entry{{Path: "missing.bin", Kind: KindFile, Size: 1 << 20}}, fileEntries(specs)...)
	raw := filepath.Join(t.TempDir(), "raw.dbkp")
	_, _, spans, err := packRaw(context.Background(), raw, src, entries, PackOptions{})
	if err != nil {
		t.Fatalf("Setup failed: packRaw() error = %v", err)
	}
	if len(spans) != 1 {
		t.Fatalf("got %d spans, want 1", len(spans))
	}

	f, err := os.Open(raw)
	if err != nil {
		t.Fatalf("Setup failed: open the archive: %v", err)
	}
	defer func() { _ = f.Close() }()
	sampled := make([]byte, len(content))
	if _, err := f.ReadAt(sampled, spans[0].offset); err != nil {
		t.Fatalf("ReadAt(%d) error = %v", spans[0].offset, err)
	}
	if !bytes.Equal(sampled, content) {
		t.Fatalf("span at %d does not point at the file content", spans[0].offset)
	}
}

// TestPackSkipIncompressible 压不动的归档要原样保留：产物和无压缩打包逐字节相同，
// 进度里不出现压缩阶段
func TestPackSkipIncompressible(t *testing.T) {
	specs := []fileSpec{{"video.bin", string(randBytes(1536 << 10))}}
	src := t.TempDir()
	writeFiles(t, src, specs)
	entries := fileEntries(specs)
	raw := packBytesAlgo(t, src, entries, AlgorithmNone)

	var phases []Phase
	compressed := filepath.Join(t.TempDir(), "backup.dbkp")
	opts := PackOptions{Algorithm: AlgorithmLZ77, Progress: func(p Progress) { phases = append(phases, p.Phase) }}
	if _, err := Pack(context.Background(), compressed, src, entries, opts); err != nil {
		t.Fatalf("Pack() error = %v", err)
	}
	lz, err := os.ReadFile(compressed)
	if err != nil {
		t.Fatalf("read the archive: %v", err)
	}
	if !bytes.Equal(raw, lz) {
		t.Fatalf("archive with LZ77 = %d bytes, want identical to the raw %d bytes", len(lz), len(raw))
	}
	for _, p := range phases {
		if p == PhaseCompressing {
			t.Fatalf("progress reports compressing, want the phase skipped entirely")
		}
	}
}

// TestPackCompressible 压得动的照常压缩：归档比原样小，还原后内容一致
func TestPackCompressible(t *testing.T) {
	specs := []fileSpec{{"text.bin", string(textBytes(1536 << 10))}}
	src := t.TempDir()
	writeFiles(t, src, specs)
	entries := scanOK(t, src)
	raw := packBytesAlgo(t, src, entries, AlgorithmNone)

	compressed := packTreeAlgo(t, src, entries, AlgorithmLZ77)
	info, err := os.Stat(compressed)
	if err != nil {
		t.Fatalf("stat the archive: %v", err)
	}
	if info.Size() >= int64(len(raw)) {
		t.Fatalf("archive with LZ77 = %d bytes, want less than raw %d bytes", info.Size(), len(raw))
	}

	dst := t.TempDir()
	if _, err := Unpack(context.Background(), compressed, dst, "", UnpackOptions{}); err != nil {
		t.Fatalf("Unpack() error = %v", err)
	}
	if err := diffTree(src, dst); err != nil {
		t.Fatalf("restored tree differs: %v", err)
	}
}
