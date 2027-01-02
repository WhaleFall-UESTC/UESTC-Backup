package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/gin-gonic/gin"
)

var (
	repoID     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	blockID    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	errInvalid = errors.New("invalid repository request")
)

type repository struct {
	root    *os.Root
	dir, id string
	db      *sql.DB
}

func (s *Store) inRepo(serve func(repository, http.ResponseWriter, *http.Request) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		w, r := c.Writer, c.Request
		name := c.Param("repo")
		r.SetPathValue("id", c.Param("id"))
		// 用同一个仓库 ID 对应数据库里的记录和磁盘上的 repo-<ID> 目录
		root, err := os.OpenRoot(s.dir)
		if err == nil {
			defer func() { _ = root.Close() }()
			err = serve(repository{root: root, dir: "repo-" + name, id: name, db: s.db}, w, r)
		}
		var tooLarge *http.MaxBytesError
		switch {
		case err == nil:
			return
		case errors.As(err, &tooLarge):
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		case errors.Is(err, errInvalid), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, context.Canceled):
			http.Error(w, "invalid or incomplete upload", http.StatusBadRequest)
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, sql.ErrNoRows):
			http.NotFound(w, r)
		// 磁盘已满和账号写满配额都返回 507，让客户端提示释放空间，同时隐藏服务器上的实际路径
		case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
			http.Error(w, "insufficient storage", http.StatusInsufficientStorage)
		default:
			http.Error(w, "repository unavailable", http.StatusInternalServerError)
		}
	}
}

const maxRepoJSON = 160 << 20

func readJSON(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	// 读到请求结束才能排除截断的上传
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return err
	}
	if json.Unmarshal(body, dst) != nil {
		return errInvalid
	}
	return nil
}

// 先在目标目录写临时文件，写完才用硬链接创建正式文件名，避免其他请求读到半个块
func publish(ctx context.Context, root *os.Root, path string, src io.Reader) error {
	dir := filepath.Dir(path)
	if err := root.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".pending-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(tmp) }()
	n, err := io.Copy(f, src)
	if err == nil && n == 0 {
		err = errInvalid
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// 两个请求同时上传同一块，只有一个能创建硬链接，另一个会得到 fs.ErrExist
	return root.Link(tmp, path)
}

func (repo repository) getEncryption(w http.ResponseWriter, r *http.Request) error {
	var data []byte
	err := repo.db.QueryRowContext(r.Context(), "SELECT encryption FROM accounts WHERE repo_id=$1 AND encryption IS NOT NULL", repo.id).Scan(&data)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, err = w.Write(data)
	return err
}

func (repo repository) putEncryption(w http.ResponseWriter, r *http.Request) error {
	// 参数丢失时不能对已有密文重新设口令，否则查缺会复用旧密钥加密的块。
	if _, err := repo.root.Stat(filepath.Join(repo.dir, "blocks")); err == nil {
		http.Error(w, "repository not empty", http.StatusConflict)
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return errInvalid
	}
	result, err := repo.db.ExecContext(r.Context(), `UPDATE accounts SET encryption=$2 WHERE repo_id=$1 AND encryption IS NULL
		AND NOT EXISTS (SELECT 1 FROM versions WHERE repo_id=$1)`, repo.id, data)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		http.Error(w, "already initialized", http.StatusConflict)
		return nil
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (repo repository) putBlock(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !blockID.MatchString(id) {
		return errInvalid
	}
	// 4 MiB 原始块之外还要容纳编码头和加密开销
	body := http.MaxBytesReader(w, r.Body, 5<<20)
	path := filepath.Join(repo.dir, "blocks", id)
	err := publish(r.Context(), repo.root, path, body)
	// 上次上传可能成功但响应丢失。这里只确认已有文件非空且能打开，客户端读取时再校验内容
	if errors.Is(err, fs.ErrExist) {
		err = repo.checkBlock(id)
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (repo repository) getBlock(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if !blockID.MatchString(id) {
		return errInvalid
	}
	return repo.download(w, filepath.Join(repo.dir, "blocks", id), "application/octet-stream")
}

func (repo repository) openObject(path string) (*os.File, error) {
	st, err := repo.root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return nil, errors.New("invalid repository object")
	}
	return repo.root.Open(path)
}

func (repo repository) checkBlock(id string) error {
	f, err := repo.openObject(filepath.Join(repo.dir, "blocks", id))
	if err != nil {
		return err
	}
	return f.Close()
}

func (repo repository) download(w http.ResponseWriter, path, contentType string) error {
	f, err := repo.openObject(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w.Header().Set("Content-Type", contentType)
	if _, err := io.Copy(w, f); err != nil {
		// 已经开始响应，直接中断连接，避免把错误文本拼进密文
		panic(http.ErrAbortHandler)
	}
	return nil
}

func (repo repository) queryMissing(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := readJSON(w, r, &q, maxRepoJSON); err != nil {
		return err
	}
	if q.BlockIDs == nil {
		return errInvalid
	}
	missing, err := repo.missing(r.Context(), sortedBlocks(q.BlockIDs))
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(map[string][]string{"missing": missing})
}

func sortedBlocks(ids []string) []string {
	slices.Sort(ids)
	return slices.Compact(ids)
}

func (repo repository) missing(ctx context.Context, ids []string) ([]string, error) {
	missing := make([]string, 0)
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !blockID.MatchString(id) {
			return nil, errInvalid
		}
		err := repo.checkBlock(id)
		// 只有文件不存在才需要补传，权限不足或读盘失败应让本次查缺失败
		if errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, id)
			continue
		}
		if err != nil {
			return nil, err
		}
	}
	return missing, nil
}
