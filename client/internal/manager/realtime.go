package manager

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/tasks"
)

// 实时备份的三个时长是常量，不进任务文件
const (
	realtimeQuiet   = 10 * time.Second // 距最近一次事件满这么久，视为变化停了下来
	realtimeMaxWait = time.Minute      // 变化一直不停也先备一次
	realtimeGap     = time.Minute      // 两次实时备份之间的最小间隔
)

// watchSource 是 fsnotify 监视器的样子，测试里换成假事件源
type watchSource interface {
	Add(dir string) error
	Remove(dir string) error
	Events() <-chan fsnotify.Event
	Errors() <-chan error
	Close() error
}

var newWatchSource = func() (watchSource, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return fsnotifySource{w}, nil
}

type fsnotifySource struct{ w *fsnotify.Watcher }

// Add 在 Windows 上每个目录默认占 64KB 缓冲，几千个目录就是几百 MB；换成 16KB，溢出按有变化处理就够了
func (s fsnotifySource) Add(dir string) error {
	return s.w.AddWith(dir, fsnotify.WithBufferSize(16*1024))
}
func (s fsnotifySource) Remove(dir string) error       { return s.w.Remove(dir) }
func (s fsnotifySource) Events() <-chan fsnotify.Event { return s.w.Events }
func (s fsnotifySource) Errors() <-chan error          { return s.w.Errors }
func (s fsnotifySource) Close() error                  { return s.w.Close() }

// realtimeWatch 是一个开了实时的任务正在监视的目录。source 是任务里的路径，root 是解掉符号链接后真正加进监视器的目录；
// 几个任务的源目录重叠时同一个目录只加一次，按 refs 的次数放手
type realtimeWatch struct {
	source string
	root   string
	filter *backup.Filter
	dirs   map[string]struct{}
	failed bool // 源目录加不上或被删了，下个 tick 重试
}

// realtimeChange 是一个任务一轮还没触发备份的变化；first 为零值表示没有待处理的变化
type realtimeChange struct {
	first, last time.Time
	run         time.Time // 最近一次为这个任务启动实时备份的时间
}

func (w *realtimeWatch) excludes(rel string, dir bool) bool {
	return w.filter != nil && w.filter.Excluded(filepath.ToSlash(rel), dir)
}

// syncWatches 按当前的任务列表核对监视集合：新开的任务建监视，关掉、删掉或改了源目录和筛选的撤掉重建，建不上的每秒重试
func (s *Scheduler) syncWatches(list []tasks.Task, now time.Time) error {
	if s.source == nil {
		return nil
	}
	live := make(map[string]bool, len(list))
	var failed []error
	for _, t := range list {
		if !t.Realtime {
			continue
		}
		live[t.ID] = true
		w := s.watches[t.ID]
		if w != nil && (w.source != t.Source || !reflect.DeepEqual(w.filter, t.Filter)) {
			s.dropWatch(t.ID)
			delete(s.pending, t.ID)
			w = nil
		}
		if w != nil && !w.failed {
			continue
		}
		fresh := w == nil
		if fresh {
			w = &realtimeWatch{source: t.Source, filter: t.Filter, dirs: map[string]struct{}{}}
			s.watches[t.ID] = w
		}
		if err := s.watch(w, t.Name); err != nil {
			w.failed = true
			// 监视没建立起来，这段时间的变化看不见，按有变化处理一次
			if fresh {
				s.changed(t.ID, now)
			}
			failed = append(failed, err)
		} else {
			w.failed = false
		}
	}
	for id := range s.watches {
		if !live[id] {
			s.dropWatch(id)
			delete(s.pending, id)
		}
	}
	return errors.Join(failed...)
}

// watch 把任务的源目录和全部子目录加进监视器。源目录加不上时返回错误，整个任务留到下个 tick 重试
func (s *Scheduler) watch(w *realtimeWatch, name string) error {
	// 源目录可能是符号链接或目录联接，WalkDir 不跟进链接，先解掉再遍历
	root, err := filepath.EvalSymlinks(w.source)
	if err != nil {
		return errs.Wrapf(err, errs.IO, "无法监视任务 %q 的源目录", name)
	}
	if err := s.source.Add(root); err != nil {
		return errs.Wrapf(err, errs.IO, "无法监视任务 %q 的源目录", name)
	}
	w.root = root
	s.retain(root, w)
	return s.walk(root, w)
}

// walk 把 root 下面的子目录逐个加进监视，被筛选规则排除的目录整棵跳过。符号链接和目录联接不进去，和备份扫描一致
func (s *Scheduler) walk(root string, w *realtimeWatch) error {
	var failed []error
	err := filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		switch {
		case dir == root:
			return err
		case err != nil || !d.IsDir():
			return nil
		}
		if rel, ok := under(w.root, dir); !ok || w.excludes(rel, true) {
			return fs.SkipDir
		}
		if err := s.source.Add(dir); err != nil {
			failed = append(failed, err)
			return nil
		}
		s.retain(dir, w)
		return nil
	})
	return errors.Join(append(failed, err)...)
}

func (s *Scheduler) retain(dir string, w *realtimeWatch) {
	w.dirs[dir] = struct{}{}
	s.refs[dir]++
}

func (s *Scheduler) release(dir string) {
	if s.refs[dir]--; s.refs[dir] <= 0 {
		delete(s.refs, dir)
		_ = s.source.Remove(dir)
	}
}

func (s *Scheduler) dropWatch(id string) {
	w := s.watches[id]
	for dir := range w.dirs {
		s.release(dir)
	}
	delete(s.watches, id)
}

// resetWatches 清掉全部监视和待触发状态；调度循环退出时调用，下次循环从头建
func (s *Scheduler) resetWatches() {
	s.watches = map[string]*realtimeWatch{}
	s.pending = map[string]realtimeChange{}
	s.refs = map[string]int{}
}

// dropDir 在目录被删或移走后停掉它和子目录的监视，盯着它的任务一起放手；删掉的正好是某个任务的根目录，那个任务留到下个 tick 重试
func (s *Scheduler) dropDir(dir string) {
	prefix := dir + string(filepath.Separator)
	for _, w := range s.watches {
		if w.root == dir {
			w.failed = true
		}
		for d := range w.dirs {
			if d == dir || strings.HasPrefix(d, prefix) {
				delete(w.dirs, d)
				s.release(d)
			}
		}
	}
}

// collectEvents 把监视器里攒下的事件按任务归类。监视器报错时事件可能已经丢了，所有任务按有变化处理一次；
// 溢出之后监视还在，不用重建，别的错误下个 tick 把监视集合重建
func (s *Scheduler) collectEvents(now time.Time) error {
	if s.source == nil {
		return nil
	}
	var watchErr error
	for {
		select {
		case ev, ok := <-s.source.Events():
			if !ok {
				return watchErr
			}
			s.handleEvent(ev, now)
		case err, ok := <-s.source.Errors():
			if !ok {
				return watchErr
			}
			for id := range s.watches {
				s.changed(id, now)
			}
			if !errors.Is(err, fsnotify.ErrEventOverflow) {
				for id := range s.watches {
					s.dropWatch(id)
				}
				watchErr = err
			}
		default:
			return watchErr
		}
	}
}

func (s *Scheduler) handleEvent(ev fsnotify.Event, now time.Time) {
	dir := s.eventIsDir(ev)
	for id, w := range s.watches {
		if rel, ok := under(w.root, ev.Name); ok && !w.excludes(rel, dir) {
			s.changed(id, now)
		}
	}
	switch {
	case dir && ev.Has(fsnotify.Create):
		// 新建的目录补加监视并遍历一遍，补上事件处理前已经写进去的子目录
		s.watchDir(ev.Name)
	case dir && (ev.Has(fsnotify.Remove) || ev.Has(fsnotify.Rename)):
		s.dropDir(ev.Name)
	}
}

// watchDir 把新建的目录加进监视，为每个盯着它且没排除它的任务补加一遍子目录
func (s *Scheduler) watchDir(dir string) {
	added := false
	for _, w := range s.watches {
		if rel, ok := under(w.root, dir); !ok || w.excludes(rel, true) {
			continue
		}
		if !added {
			if s.source.Add(dir) != nil {
				return
			}
			added = true
		}
		s.retain(dir, w)
		_ = s.walk(dir, w)
	}
}

// eventIsDir 判断事件是不是落在目录上：新建的看一眼磁盘，删掉或移走的只能查监视集合，其余都当文件
func (s *Scheduler) eventIsDir(ev fsnotify.Event) bool {
	switch {
	case ev.Has(fsnotify.Create):
		info, err := os.Stat(ev.Name)
		return err == nil && info.IsDir()
	case ev.Has(fsnotify.Remove), ev.Has(fsnotify.Rename):
		return s.refs[ev.Name] > 0
	}
	return false
}

// under 返回 path 相对 source 的路径，不在其下时 ok 为 false
func under(source, path string) (string, bool) {
	rel, err := filepath.Rel(source, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func (s *Scheduler) changed(id string, now time.Time) {
	c := s.pending[id]
	if c.first.IsZero() {
		c.first = now
	}
	c.last = now
	s.pending[id] = c
}

// fireRealtime 为到点的变化启动实时备份：变化停下来满 realtimeQuiet，或持续了 realtimeMaxWait，距上次实时备份满 realtimeGap。
// 启动前重新读任务文件并核对口令，任务被改、被删、开关关了或口令变了都放弃这次，等下个 tick 重新核对
func (s *Scheduler) fireRealtime(session scheduleSession, list []tasks.Task, now time.Time) error {
	for _, t := range list {
		c := s.pending[t.ID]
		if !t.Realtime || c.first.IsZero() ||
			now.Sub(c.last) < realtimeQuiet && now.Sub(c.first) < realtimeMaxWait || now.Sub(c.run) < realtimeGap {
			continue
		}
		password, saved := s.schedulePassword(t, session)
		if needsPassword(t) && password == "" {
			continue
		}
		_, err := s.remote.startTaskBackup(t, password, backupRun{
			workspace: session.workspace,
			trigger:   "realtime",
			claim: func() error {
				r := s.remote
				r.mu.Lock()
				defer r.mu.Unlock()
				if !r.matchesSchedule(session) {
					return errs.ErrJobBusy
				}
				if current, persisted := s.passwordLocked(session.workspace, t); current != password || persisted != saved {
					return errs.ErrJobBusy
				}
				return session.workspace.claimRealtime(t)
			},
			onResult: s.wrongPassword(session, saved),
		})
		if errors.Is(err, errs.ErrJobBusy) {
			continue
		}
		if err != nil {
			return err
		}
		// 这一轮已经交给作业；作业运行期间来的变化另起一轮
		s.pending[t.ID] = realtimeChange{run: now}
		return nil
	}
	return nil
}
