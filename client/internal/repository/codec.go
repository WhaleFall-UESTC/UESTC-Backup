package repository

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"time"

	"client/internal/errs"
)

const (
	maxBlockPlain    = 4<<20 + 16
	maxManifestPlain = 64 << 20
	envelopeVersion  = 1
)

// Codec 持有一次解锁得到的仓库密钥
type Codec struct{ key []byte }

func (c *Codec) objectCipher(kind, id string) (cipher.AEAD, []byte, error) {
	domain := "uestc-backup/v1/" + kind + "/" + id
	key, err := hkdf.Key(sha256.New, c.key, nil, domain, 32)
	if err != nil {
		return nil, nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	return aead, append([]byte{envelopeVersion}, domain...), err
}

func (c *Codec) seal(kind, id string, extra, plain []byte, limit int) ([]byte, error) {
	if len(plain) > limit {
		return nil, fmt.Errorf("仓库对象超过大小限制: %s", kind)
	}
	aead, aad, err := c.objectCipher(kind, id)
	if err != nil {
		return nil, err
	}
	return aead.Seal([]byte{envelopeVersion}, nil, plain, append(aad, extra...)), nil //nolint:gosec // GCM 由标准库生成并保存随机 nonce
}

func (c *Codec) open(kind, id string, extra, data []byte, limit int) ([]byte, error) {
	aead, aad, err := c.objectCipher(kind, id)
	if err != nil {
		return nil, err
	}
	if len(data) < 1+aead.Overhead() || len(data) > 1+aead.Overhead()+limit || data[0] != envelopeVersion {
		return nil, errs.ErrCorrupted
	}
	plain, err := aead.Open(nil, nil, data[1:], append(aad, extra...))
	if err != nil {
		return nil, errs.ErrCorrupted
	}
	return plain, nil
}

// SealBlock 封装已编码的块并认证块 ID
func (c *Codec) SealBlock(id BlockID, encoded []byte) ([]byte, error) {
	if !validID(string(id), 64) {
		return nil, errs.ErrCorrupted
	}
	return c.seal("block", string(id), nil, encoded, maxBlockPlain)
}

// OpenBlock 认证并解封块
func (c *Codec) OpenBlock(id BlockID, data []byte) ([]byte, error) {
	if !validID(string(id), 64) {
		return nil, errs.ErrCorrupted
	}
	return c.open("block", string(id), nil, data, maxBlockPlain)
}

func manifestFields(v Version) ([]byte, error) {
	if !validID(string(v.Info.ID), 32) || v.Info.CreatedAt.IsZero() || len(v.BlockIDs) > maxManifestPlain/64 {
		return nil, errs.ErrCorrupted
	}
	stamp := v.Info.CreatedAt.UTC().Format(time.RFC3339Nano)
	extra := append([]byte{byte(len(stamp))}, stamp...)
	ids := sortedBlocks(v.BlockIDs)
	extra = binary.BigEndian.AppendUint32(extra, uint32(len(ids)))
	for _, id := range ids {
		if !validID(string(id), 64) {
			return nil, errs.ErrCorrupted
		}
		extra = append(extra, id...)
	}
	return extra, nil
}

// SealManifest 将清单与公开版本信息及引用集合绑定
func (c *Codec) SealManifest(v Version) ([]byte, error) {
	extra, err := manifestFields(v)
	if err != nil {
		return nil, err
	}
	return c.seal("manifest", string(v.Info.ID), extra, v.Manifest, maxManifestPlain)
}

// OpenManifest 认证并解封版本清单
func (c *Codec) OpenManifest(v Version) ([]byte, error) {
	extra, err := manifestFields(v)
	if err != nil {
		return nil, err
	}
	return c.open("manifest", string(v.Info.ID), extra, v.Manifest, maxManifestPlain)
}
