package manager

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/tasks"
)

// 作业的类别和状态，值原样发给前端
const (
	KindBackup  = "backup"
	KindVerify  = "verify"
	KindRestore = "restore"

	StateRunning   = "running"
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// progressInterval 是同一阶段两条进度事件的最小间隔，和命令行的节流一致
const progressInterval = 100 * time.Millisecond

// SkipInfo 是一条被跳过的节点和原因
type SkipInfo struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Result 是一次作业的结果，正常结束和失败才有，取消的作业没有
type Result struct {
	Files       int           `json:"files"`
	Renamed     int           `json:"renamed"`
	Skipped     int           `json:"skipped"`
	Bytes       int64         `json:"bytes"`
	Skips       []SkipInfo    `json:"skips"`
	Excluded    []string      `json:"excluded,omitempty"`
	Unsupported []string      `json:"unsupported"`
	Code        int           `json:"code"`
	Message     string        `json:"message"`
	Duration    time.Duration `json:"duration"`

	UploadedBlocks    int    `json:"uploaded_blocks,omitempty"`
	UploadedManifests int    `json:"uploaded_manifests,omitempty"`
	ExpiredVersions   int    `json:"expired_versions,omitempty"`
	RetentionWarning  string `json:"retention_warning,omitempty"`
}

// Snapshot 是作业在某一刻的完整状态，事件和查询发的都是它
type Snapshot struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	State      string  `json:"state"`
	TaskID     string  `json:"task_id"`
	Task       string  `json:"task"`
	Phase      string  `json:"phase"`
	Path       string  `json:"path"`
	DoneFiles  int     `json:"done_files"`
	TotalFiles int     `json:"total_files"`
	DoneBytes  int64   `json:"done_bytes"`
	TotalBytes int64   `json:"total_bytes"`
	Result     *Result `json:"result"`
}

var (
	jobsMu    sync.Mutex
	jobs      = map[string]*job{}
	nextJobID int
	subs      = map[int]func(Snapshot){}
	nextSubID int
)

// job 是一个作业的可变状态，读写都在 jobsMu 之内
type job struct {
	id      string
	kind    string
	taskID  string
	task    string
	archive string
	state   string
	prog    backup.Progress
	result  *Result
	cancel  context.CancelFunc
	done    chan struct{}
}

// snapshotValue 取一份完整的作业状态，锁内使用；Result 结束后就不再变，可以带到锁外用
func (j *job) snapshotValue() Snapshot {
	return Snapshot{
		ID:         j.id,
		Kind:       j.kind,
		State:      j.state,
		TaskID:     j.taskID,
		Task:       j.task,
		Phase:      j.prog.Phase.String(),
		Path:       j.prog.Path,
		DoneFiles:  j.prog.DoneFiles,
		TotalFiles: j.prog.TotalFiles,
		DoneBytes:  j.prog.DoneBytes,
		TotalBytes: j.prog.TotalBytes,
		Result:     j.result,
	}
}

// taskAlgorithms 把任务文件里的算法名换成引擎的枚举
var taskAlgorithms = map[string]backup.Algorithm{
	"none":    backup.AlgorithmNone,
	"lz77":    backup.AlgorithmLZ77,
	"huffman": backup.AlgorithmHuffman,
}

// StartBackup 起备份作业并返回作业号；任务不存在、校验不过或加密任务没给口令时当场报错
func StartBackup(name, password string) (string, error) {
	return (&RemoteSession{}).StartBackup(name, password)
}

// StartBackup 使用当前客户端的登录状态运行任务
func (s *RemoteSession) StartBackup(name, password string) (string, error) {
	list, err := ListTasks()
	if err != nil {
		return "", err
	}
	i := tasks.Find(list, name)
	if i < 0 {
		return "", errs.Newf(errs.InvalidArgument, "task %q not found", name)
	}
	t := list[i]
	algo, ok := taskAlgorithms[t.Algorithm]
	if !ok {
		return "", errs.Newf(errs.InvalidArgument, "task %q: unknown algorithm %q", t.Name, t.Algorithm)
	}
	if t.TargetKind == tasks.TargetLocal || t.TargetKind == tasks.TargetRemote {
		return s.startRepositoryBackup(t, algo, password)
	}
	if _, _, err := SplitArchivePath(t.Destination); err != nil {
		return "", err
	}
	if t.Encrypted && password == "" {
		return "", errs.Newf(errs.InvalidArgument, "task %q is encrypted, password is required", t.Name)
	}
	if err := tasks.Validate(t); err != nil {
		return "", err
	}
	// 归档加没加密跟着任务标记走，没标记的任务不给口令，密文归档不会被悄悄换成明文
	if !t.Encrypted {
		password = ""
	}
	return start(jobSpec{kind: KindBackup, taskID: t.ID, task: t.Name, archive: t.Destination}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		return runBackup(ctx, t, algo, password, emit)
	})
}

// runBackup 扫描源目录并打包，扫描和打包跳过的节点都记进结果，和命令行退 9 用的是同一份。
// 结果里的文件数只数普通文件：目录和符号链接也会进归档，但界面上说的文件数不包括它们
func runBackup(ctx context.Context, t tasks.Task, algo backup.Algorithm, password string, emit func(backup.Progress)) (*Result, error) {
	entries, excluded, scanSkips, err := t.Scan()
	if err != nil {
		return nil, err
	}
	packSkips, err := backup.Pack(ctx, t.Destination, t.Source, entries, backup.PackOptions{
		Algorithm: algo,
		Password:  password,
		Progress:  emit,
	})
	if err != nil {
		return nil, err
	}
	missed := make(map[string]struct{}, len(packSkips))
	for _, skip := range packSkips {
		missed[skip.Path] = struct{}{}
	}
	skips := append(scanSkips, packSkips...)
	res := &Result{Skipped: len(skips), Skips: skipInfos(skips), Excluded: excluded}
	for _, e := range entries {
		if e.Kind != backup.KindFile {
			continue
		}
		if _, skipped := missed[e.Path]; !skipped {
			res.Files++
			res.Bytes += e.Size
		}
	}
	return res, nil
}

// skipInfos 把引擎的跳过记录换成给前端的样子
func skipInfos(skips []backup.Skip) []SkipInfo {
	var out []SkipInfo
	for _, s := range skips {
		out = append(out, SkipInfo{Path: s.Path, Reason: s.Err.Error()})
	}
	return out
}

// StartVerify 起一个校验作业并返回作业号
func StartVerify(archive, password string) (string, error) {
	return start(jobSpec{kind: KindVerify, archive: archive}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		return runVerify(ctx, archive, password, emit)
	})
}

// StartRestore 起一个还原作业并返回作业号，conflict 是遇到已有文件的处理办法，only 为空时还原整份归档
func StartRestore(archive, dst, password string, conflict backup.Conflict, only []string) (string, error) {
	return start(jobSpec{kind: KindRestore, archive: archive}, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		opts := backup.UnpackOptions{
			Conflict: conflict,
			Only:     only,
			Progress: emit,
		}
		r, err := backup.Unpack(ctx, archive, dst, password, opts)
		if err != nil {
			return nil, err
		}
		return &Result{
			Files: r.Restored, Renamed: r.Renamed, Skipped: r.Skipped,
			Bytes: r.Bytes, Unsupported: r.Unsupported,
		}, nil
	})
}

// runVerify 把整份归档核对一遍，文件数和字节数取进度走到的位置
func runVerify(ctx context.Context, archive, password string, emit func(backup.Progress)) (*Result, error) {
	var last backup.Progress
	err := backup.Verify(ctx, archive, password, backup.VerifyOptions{
		Progress: func(p backup.Progress) { last = p; emit(p) },
	})
	if err != nil {
		return nil, err
	}
	return &Result{Files: last.DoneFiles, Bytes: last.DoneBytes}, nil
}

// jobSpec 是作业的来源信息，备份带任务 ID 和名字，校验和还原带归档路径
type jobSpec struct {
	kind    string
	taskID  string
	task    string
	archive string
}

// progressThrottle 决定一条进度要不要发布：阶段变化必发，同一阶段至少隔 progressInterval。
// 只被作业的 goroutine 触碰；now 可以替换，测试里用假时钟
type progressThrottle struct {
	lastPhase backup.Phase
	lastEmit  time.Time
	now       func() time.Time
}

// allow 判断这条进度发不发，发了就记下这次的时间
func (pt *progressThrottle) allow(p backup.Progress) bool {
	now := pt.now()
	if p.Phase != pt.lastPhase || now.Sub(pt.lastEmit) >= progressInterval {
		pt.lastPhase, pt.lastEmit = p.Phase, now
		return true
	}
	return false
}

// runJob 在自己的 goroutine 里跑作业：进度经节流发给订阅者，结束时定状态、留结果、发最后一帧
func runJob(ctx context.Context, j *job, exec func(ctx context.Context, emit func(backup.Progress)) (*Result, error)) {
	defer j.cancel()
	started := time.Now()

	throttle := progressThrottle{now: time.Now}
	emit := func(p backup.Progress) {
		jobsMu.Lock()
		j.prog = p // 查询永远拿到最新进度，节流只管发布
		send := throttle.allow(p)
		var snap Snapshot
		if send {
			snap = j.snapshotValue()
		}
		jobsMu.Unlock()
		if send {
			publish(snap)
		}
	}

	result, err := exec(ctx, emit)

	jobsMu.Lock()
	switch {
	case errors.Is(err, context.Canceled):
		j.state = StateCancelled
	case err != nil:
		j.state = StateFailed
		failure := failedResult(err, started)
		if result != nil {
			result.Code, result.Message, result.Duration = failure.Code, failure.Message, failure.Duration
			failure = result
		}
		j.result = failure
	default:
		j.state = StateDone
		if j.kind == KindBackup && result.Skipped > 0 {
			result.Code = int(errs.PartialBackup)
		}
		result.Duration = time.Since(started)
		j.result = result
	}
	if err := recordJob(j, started); err != nil && j.result != nil && j.result.Message == "" {
		j.result.Message = fmt.Sprintf("save run history: %v", err)
	}
	snap := j.snapshotValue()
	jobsMu.Unlock()
	close(j.done)
	publish(snap)
}

// failedResult 把失败原因整理成结果，类别码让前端不用去匹配文字
func failedResult(err error, started time.Time) *Result {
	code := int(errs.IO)
	var e *errs.Error
	if errors.As(err, &e) {
		code = int(e.Code)
	}
	return &Result{Code: code, Message: err.Error(), Duration: time.Since(started)}
}

// publish 把快照发给全部订阅者，回调在锁外调用
func publish(snap Snapshot) {
	jobsMu.Lock()
	var fns []func(Snapshot)
	for _, fn := range subs {
		fns = append(fns, fn)
	}
	jobsMu.Unlock()
	for _, fn := range fns {
		fn(snap)
	}
}

// GetJob 查一个作业的当前状态，作业号不存在报错
func GetJob(id string) (Snapshot, error) {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	j := jobs[id]
	if j == nil {
		return Snapshot{}, errs.Newf(errs.InvalidArgument, "job %q not found", id)
	}
	return j.snapshotValue(), nil
}

// Snapshots 返回全部作业的快照，按启动顺序排好，界面重载后靠它恢复
func Snapshots() []Snapshot {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	out := make([]Snapshot, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, j.snapshotValue())
	}
	sort.Slice(out, func(i, k int) bool {
		a, _ := strconv.Atoi(strings.TrimPrefix(out[i].ID, "job-"))
		b, _ := strconv.Atoi(strings.TrimPrefix(out[k].ID, "job-"))
		return a < b
	})
	return out
}

// Subscribe 订阅作业事件，之后发布的每个快照都会回调 fn；回调不许阻塞，返回退订函数
func Subscribe(fn func(Snapshot)) func() {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	nextSubID++
	id := nextSubID
	subs[id] = fn
	return func() {
		jobsMu.Lock()
		defer jobsMu.Unlock()
		delete(subs, id)
	}
}

// Cancel 请作业停下来；作业号不存在报错，已经结束的作业无事可做
func Cancel(id string) error {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	j := jobs[id]
	if j == nil {
		return errs.Newf(errs.InvalidArgument, "job %q not found", id)
	}
	j.cancel()
	return nil
}
