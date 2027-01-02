package repository

import (
	"bytes"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"client/internal/errs"
)

const (
	metadataName       = ".encryption"
	repositoryRounds   = 600000
	metadataHeaderSize = 37
	verifier           = "uestc-backup repository v1"
	metadataSize       = metadataHeaderSize + 1 + 28 + len(verifier)
)

// Unlock 读取仓库密钥，或为尚未存储对象的空仓库设置口令
func (l *Local) Unlock(ctx context.Context, password string, initialize bool) (*Codec, error) {
	if password == "" {
		return nil, errs.ErrWrongPassword
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path := filepath.Join(l.path, metadataName)
	c, err := readUnlock(ctx, path, password)
	if !initialize || !errors.Is(err, fs.ErrNotExist) {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.ErrCorrupted
		}
		return c, err
	}
	empty, err := l.canInitialize()
	if err != nil {
		return nil, err
	}
	if !empty {
		c, err := readUnlock(ctx, path, password)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.ErrCorrupted
		}
		return c, err
	}
	c, data, err := newMetadata(password)
	if err != nil {
		return nil, err
	}
	err = publishLocalFile(ctx, path, bytes.NewReader(data))
	if errors.Is(err, fs.ErrExist) {
		return readUnlock(ctx, path, password)
	}
	if err != nil {
		return nil, err
	}
	return c, nil
}

// 本地和远端仓库使用相同的解锁参数。换一台电脑时，读回这些参数再输入原口令就能得到相同的密钥
func newMetadata(password string) (*Codec, []byte, error) {
	header := append([]byte{envelopeVersion}, make([]byte, 32)...)
	rand.Read(header[1:])
	header = binary.BigEndian.AppendUint32(header, repositoryRounds)
	c, err := deriveCodec(password, header)
	if err != nil {
		return nil, nil, err
	}
	sealed, err := c.seal("metadata", "", header, []byte(verifier), len(verifier))
	if err != nil {
		return nil, nil, err
	}
	// 头部记录格式、随机盐和计算轮数，后面附上加密的校验文本，供下次解锁时验证口令
	return c, append(header, sealed...), nil
}

func (l *Local) canInitialize() (bool, error) {
	for _, dir := range []string{"blocks", "versions"} {
		entries, err := os.ReadDir(filepath.Join(l.path, dir))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, err
		}
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), ".pending-") {
				return false, nil
			}
		}
	}
	return true, nil
}

func deriveCodec(password string, header []byte) (*Codec, error) {
	key, err := pbkdf2.Key(sha256.New, password, header[1:33], repositoryRounds, 32)
	if err != nil {
		return nil, err
	}
	return &Codec{key: key}, nil
}

func readUnlock(ctx context.Context, path, password string) (*Codec, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errs.ErrCorrupted
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return decodeMetadata(ctx, f, password)
}

func decodeMetadata(ctx context.Context, f io.Reader, password string) (*Codec, error) {
	data, err := io.ReadAll(io.LimitReader(f, int64(metadataSize+1)))
	if err != nil {
		return nil, err
	}
	if len(data) != metadataSize || data[0] != envelopeVersion || binary.BigEndian.Uint32(data[33:37]) != repositoryRounds || data[37] != envelopeVersion {
		return nil, errs.ErrCorrupted
	}
	c, err := deriveCodec(password, data[:metadataHeaderSize])
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	plain, err := c.open("metadata", "", data[:metadataHeaderSize], data[metadataHeaderSize:], len(verifier))
	if err != nil || string(plain) != verifier {
		return nil, errs.ErrWrongPassword
	}
	return c, nil
}
