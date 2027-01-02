package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"

	"client/internal/errs"
	"client/internal/repository"
)

const repositoryBlockSize = 4 << 20
const blockHeaderSize = 6

func repositoryBlockID(raw []byte) repository.BlockID {
	sum := sha256.Sum256(raw)
	return repository.BlockID(hex.EncodeToString(sum[:]))
}

func encodeRepositoryBlock(ctx context.Context, raw []byte, algo Algorithm) ([]byte, error) {
	body := raw
	if algo != AlgorithmNone {
		var compressed bytes.Buffer
		if err := compress(ctx, algo, bytes.NewReader(raw), &compressed); err != nil {
			return nil, err
		}
		if compressed.Len() < len(raw) {
			body = compressed.Bytes()
		} else {
			algo = AlgorithmNone
		}
	}
	encoded := binary.BigEndian.AppendUint16(nil, uint16(algo))
	encoded = binary.BigEndian.AppendUint32(encoded, uint32(len(raw)))
	return append(encoded, body...), nil
}

type cappedBlock struct {
	bytes.Buffer
	limit int
}

func (b *cappedBlock) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errs.ErrCorrupted
	}
	return b.Buffer.Write(p)
}

func decodeRepositoryBlock(encoded []byte) ([]byte, error) {
	if len(encoded) < blockHeaderSize {
		return nil, errs.ErrCorrupted
	}
	algo := Algorithm(binary.BigEndian.Uint16(encoded))
	size := int(binary.BigEndian.Uint32(encoded[2:]))
	body := encoded[blockHeaderSize:]
	if size <= 0 || size > repositoryBlockSize || len(body) > size || !algo.compressible() {
		return nil, errs.ErrCorrupted
	}
	if algo == AlgorithmNone {
		if len(body) != size {
			return nil, errs.ErrCorrupted
		}
		return body, nil
	}
	output := &cappedBlock{limit: size}
	if err := decompress(algo, bytes.NewReader(body), output); err != nil || output.Len() != size {
		return nil, errs.ErrCorrupted
	}
	return output.Bytes(), nil
}

func readRepositoryBlock(ctx context.Context, store repository.Store, codec *repository.Codec, id repository.BlockID) ([]byte, error) {
	// 本地文件和远端下载都从这里读密文，先解密再解码，最后按原始内容重算块 ID
	in, err := store.OpenBlock(ctx, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = in.Close() }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ciphertext, err := io.ReadAll(io.LimitReader(in, repositoryBlockSize+blockHeaderSize+30))
	if err != nil {
		return nil, err
	}
	encoded, err := codec.OpenBlock(id, ciphertext)
	if err != nil {
		return nil, err
	}
	raw, err := decodeRepositoryBlock(encoded)
	if err != nil || repositoryBlockID(raw) != id {
		return nil, errs.ErrCorrupted
	}
	return raw, nil
}
