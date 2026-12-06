package backup

import (
	"bytes"
	"context"
	"os"
)

// 每个文件抽开头这么多字节试压；估算出的压缩比达到 skipRatio 就跳过压缩阶段。
// 256 KiB 对"压不压得动"的二元判断足够，估算整份压缩比需要的 1 MiB 只在
// 离阈值很远时有意义，这里只做判断
const (
	samplePerFile = 256 << 10
	skipRatio     = 0.98
)

// dataSpan 是一条文件记录的数据区在不压缩归档里的位置
type dataSpan struct {
	offset int64
	size   int64
}

// worthCompressing 试压每个文件的开头，按文件大小加权估算整份归档的压缩比，
// 压得动才返回 true。抽样读不了、试压出错都按压得动处理，反正压完还有
// 比大小这道兜底；只有取消原样往上抛
func worthCompressing(ctx context.Context, algo Algorithm, raw string, spans []dataSpan) (bool, error) {
	f, err := os.Open(raw)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()

	var est, total float64
	var sample []byte
	for _, s := range spans {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		n := s.size
		if n > samplePerFile {
			n = samplePerFile
		}
		if n <= 0 {
			continue
		}
		if int64(len(sample)) < n {
			sample = make([]byte, n)
		}
		buf := sample[:n]
		if _, err := f.ReadAt(buf, s.offset); err != nil {
			return false, nil
		}
		var out bytes.Buffer
		if err := compress(ctx, algo, bytes.NewReader(buf), &out); err != nil {
			if ctx.Err() != nil {
				return false, err
			}
			return false, nil
		}
		est += float64(s.size) * (float64(out.Len()) / float64(n))
		total += float64(s.size)
	}
	return total > 0 && est/total < skipRatio, nil
}
