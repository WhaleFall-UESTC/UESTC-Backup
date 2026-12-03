package huffman

import "bufio"

// bitWriter 用 64 位累加器攒码值，攒满一字节写一字节，位序高位在前
type bitWriter struct {
	w   *bufio.Writer
	acc uint64
	n   uint8 // acc 里还没写出的位数，一个码写完不超过 7
}

// write 追加一个查表码。查表码不超过 maxFastBits 位，加上累加器里剩的
// 不足一字节，不会越过 64 位
func (b *bitWriter) write(c code) error {
	b.acc = b.acc<<c.n | c.bits
	b.n += c.n
	for b.n >= 8 {
		b.n -= 8
		if err := b.w.WriteByte(byte(b.acc >> b.n)); err != nil {
			return err
		}
	}
	return nil
}

// writeSlow 按位写超长码，码长超过累加器容量时才走这条路
func (b *bitWriter) writeSlow(s string) error {
	for i := 0; i < len(s); i++ {
		b.acc = b.acc<<1 | uint64(s[i]-'0')
		if b.n++; b.n == 8 {
			b.n = 0
			if err := b.w.WriteByte(byte(b.acc)); err != nil {
				return err
			}
		}
	}
	return nil
}

// flush 写出末尾不足一字节的部分，低位补零
func (b *bitWriter) flush() error {
	if b.n == 0 {
		return nil
	}
	acc := b.acc << (8 - b.n)
	b.acc, b.n = 0, 0
	return b.w.WriteByte(byte(acc))
}

type bitReader struct {
	r   *bufio.Reader
	cur byte
	n   uint8 // cur 里还没用掉的位数
}

// next 返回下一位
func (b *bitReader) next() (byte, error) {
	if b.n == 0 {
		c, err := b.r.ReadByte()
		if err != nil {
			return 0, err
		}
		b.cur, b.n = c, 8
	}
	b.n--
	return (b.cur >> b.n) & 1, nil
}

// rest 返回当前字节还没用掉的位数和这些位的值
func (b *bitReader) rest() (uint8, byte) {
	return b.n, b.cur & ((1 << b.n) - 1)
}
