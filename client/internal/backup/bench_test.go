package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// benchSamples 是 BENCH_VIDEO、BENCH_TEXT 指向的样本文件，没设的跳过
var benchSamples = []struct{ name, path string }{
	{"video", os.Getenv("BENCH_VIDEO")},
	{"text", os.Getenv("BENCH_TEXT")},
}

// BenchmarkPack 对样本跑完整的 Pack，无压缩、LZ77、Huffman 各一遍：
// 压不动跳过这类管线层面的收益在这里体现，单阶段的账看 BenchmarkStages
func BenchmarkPack(b *testing.B) {
	algos := []struct {
		name string
		algo Algorithm
	}{
		{"none", AlgorithmNone},
		{"lz77", AlgorithmLZ77},
		{"huffman", AlgorithmHuffman},
	}
	for _, s := range benchSamples {
		if s.path == "" {
			continue
		}
		info, err := os.Stat(s.path)
		if err != nil {
			b.Fatal(err)
		}
		src := filepath.Dir(s.path)
		entries := []Entry{{Path: filepath.Base(s.path), Kind: KindFile, Size: info.Size(), Mode: info.Mode(), ModTime: info.ModTime()}}
		for _, a := range algos {
			b.Run(s.name+"/"+a.name, func(b *testing.B) {
				b.SetBytes(info.Size())
				for i := 0; i < b.N; i++ {
					dst := filepath.Join(b.TempDir(), "out.dbkp")
					if _, err := Pack(context.Background(), dst, src, entries, PackOptions{Algorithm: a.algo}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// BenchmarkStages 把样本按打包的各个阶段各计一遍时。MB/s 一律按原始文件大小算，
// 阶段之间可以直接比；压缩阶段另外报出压缩比
func BenchmarkStages(b *testing.B) {
	for _, s := range benchSamples {
		if s.path == "" {
			continue
		}
		info, err := os.Stat(s.path)
		if err != nil {
			b.Fatal(err)
		}
		dir := b.TempDir()
		raw := filepath.Join(dir, "raw.dbkp")
		src := filepath.Dir(s.path)
		entries := []Entry{{Path: filepath.Base(s.path), Kind: KindFile, Size: info.Size(), Mode: info.Mode(), ModTime: info.ModTime()}}
		if _, _, _, err := packRaw(context.Background(), raw, src, entries, PackOptions{}); err != nil {
			b.Fatal(err)
		}

		ctx := context.Background()
		stages := []struct {
			name string
			run  func(out string) (written int64, err error)
		}{
			{"pack", func(string) (int64, error) {
				_, n, _, err := packRaw(ctx, raw, src, entries, PackOptions{})
				return n, err
			}},
			{"lz77", func(out string) (int64, error) { return compressFile(ctx, raw, out, AlgorithmLZ77) }},
			{"huffman", func(out string) (int64, error) { return compressFile(ctx, raw, out, AlgorithmHuffman) }},
			{"aes", func(out string) (int64, error) { return 0, encryptFile(ctx, raw, out, "bench") }},
		}
		for _, st := range stages {
			b.Run(s.name+"/"+st.name, func(b *testing.B) {
				b.SetBytes(info.Size())
				for i := 0; i < b.N; i++ {
					n, err := st.run(filepath.Join(dir, st.name+".out"))
					if err != nil {
						b.Fatal(err)
					}
					if st.name == "lz77" || st.name == "huffman" {
						b.ReportMetric(float64(n)/float64(info.Size()), "ratio")
					}
				}
			})
		}
	}
}
