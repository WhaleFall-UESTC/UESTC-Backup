package lz77

import (
	"bytes"
	"io"
	"os"
	"testing"
)

// benchSamples 是 BENCH_VIDEO、BENCH_TEXT 指向的样本文件，没设的跳过：
// 视频压不动，文本重复多，两种数据走哈希链的代价差得远
var benchSamples = []struct{ name, path string }{
	{"video", os.Getenv("BENCH_VIDEO")},
	{"text", os.Getenv("BENCH_TEXT")},
}

// BenchmarkCompress 把样本从内存压到 io.Discard，不掺文件读写的开销
func BenchmarkCompress(b *testing.B) {
	for _, s := range benchSamples {
		if s.path == "" {
			continue
		}
		data, err := os.ReadFile(s.path)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(s.name, func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for i := 0; i < b.N; i++ {
				if err := Compress(bytes.NewReader(data), io.Discard); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
