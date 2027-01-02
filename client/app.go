package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/manager"
	"client/internal/repository"
	"client/internal/tasks"
)

// App 是绑定层：方法只转调 manager，进度经订阅转成前端事件，业务都在 manager 里
type App struct {
	ctx               context.Context
	unsubJob          func()
	remote            manager.RemoteSession
	scheduler         *manager.Scheduler
	stopSchedule      func()
	remoteOrigin      string
	remoteCert        string
	trayExitRequested bool
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{remoteOrigin: "https://backup.sonic-aged.site"}
}

// startup 保存上下文并订阅作业事件，之后前端经 job:progress、job:finished 收快照
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.remote.RememberRemote(a.remoteOrigin, a.remoteCert)
	a.scheduler = manager.NewScheduler(&a.remote)
	a.remote.OnExpired = func(target string) { runtime.EventsEmit(a.ctx, "account:expired", target) }
	a.unsubJob = manager.Subscribe(func(s manager.Snapshot) {
		w := a.remote.Workspace()
		if !w.Owns(s) {
			return
		}
		name := "job:progress"
		if s.State != manager.StateRunning {
			name = "job:finished"
		}
		runtime.EventsEmit(a.ctx, name, s, w.Target())
	})
	a.startTray()
	a.startScheduler()
}

// shutdown 退订作业事件，窗口关掉后不再往死掉的上下文发事件
func (a *App) shutdown(_ context.Context) {
	a.stopScheduler()
	stopTray()
	a.unsubJob()
}

// Reply 是不带数据的返回值，Code 是 errs 的类别码，0 是成功
type Reply struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

// HistoryReply 是运行记录列表的返回值
type HistoryReply struct {
	Reply
	History []manager.RunRecord `json:"history"`
}

// SettingsReply 是设置和配置文件路径的返回值
type SettingsReply struct {
	Reply
	Settings    manager.Settings `json:"settings"`
	TasksPath   string           `json:"tasks_path"`
	HistoryPath string           `json:"history_path"`
}

// AppInfoReply 返回版本、系统信息和当前用户目录
type AppInfoReply struct {
	Reply
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	ConfigDir string `json:"config_dir"`
	HomeDir   string `json:"home_dir"`
}

// JobReply 是起作业的返回值，成功时带作业号
type JobReply struct {
	Reply
	JobID string `json:"job_id,omitempty"`
}

// RepositoryDeleteReply 返回已移除的版本及数据块保留提示
type RepositoryDeleteReply struct {
	Reply
	ID      repository.VersionID `json:"id,omitempty"`
	Warning string               `json:"warning,omitempty"`
}

// RepositoryReply 返回仓库位置和已提交版本
type RepositoryReply struct {
	Reply
	Path     string                   `json:"path"`
	Versions []repository.VersionInfo `json:"versions"`
}

// ArchiveInfoReply 是归档公开信息，不需要口令
type ArchiveInfoReply struct {
	Reply
	Encrypted bool  `json:"encrypted"`
	Size      int64 `json:"size"`
}

// ArchiveRecord 是文件树需要的记录字段
type ArchiveRecord struct {
	Path    string `json:"path"`
	Kind    int    `json:"kind"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

// RecordsReply 是归档清单的返回值
type RecordsReply struct {
	Reply
	Records []ArchiveRecord `json:"records"`
}

// reply 把错误折进返回值，前端拿类别码区分，不去匹配文字
func reply(err error) Reply {
	if err == nil {
		return Reply{}
	}
	code := int(errs.IO)
	var e *errs.Error
	if errors.As(err, &e) {
		code = int(e.Code)
	}
	return Reply{Code: code, Message: err.Error()}
}

// ListHistory 读出最近 200 条运行记录，最新的在最前面
func (a *App) ListHistory() HistoryReply {
	list, err := a.remote.Workspace().ListHistory()
	if err != nil {
		return HistoryReply{Reply: reply(err)}
	}
	if list == nil {
		list = []manager.RunRecord{}
	}
	return HistoryReply{History: list}
}

// GetSettings 读出默认设置和任务、记录文件的路径
func (a *App) GetSettings() SettingsReply {
	got, err := manager.GetSettings()
	if err != nil {
		return SettingsReply{Reply: reply(err)}
	}
	w := a.remote.Workspace()
	tasksPath, err := w.TasksPath()
	if err != nil {
		return SettingsReply{Reply: reply(err)}
	}
	historyPath, err := w.HistoryPath()
	if err != nil {
		return SettingsReply{Reply: reply(err)}
	}
	return SettingsReply{Settings: got, TasksPath: tasksPath, HistoryPath: historyPath}
}

// SaveSettings 保存默认设置
func (a *App) SaveSettings(settings manager.Settings) Reply {
	return reply(manager.SaveSettings(settings))
}

// GetAppInfo 返回构建版本和系统信息
func (a *App) GetAppInfo() AppInfoReply {
	dir, err := manager.ConfigDirPath()
	if err != nil {
		return AppInfoReply{Reply: reply(err)}
	}
	home, _ := os.UserHomeDir()
	return AppInfoReply{Version: version, OS: goruntime.GOOS, Arch: goruntime.GOARCH, ConfigDir: dir, HomeDir: home}
}

// AddTask 新增一条任务，名字重复或校验不过时报错
func (a *App) AddTask(task tasks.Task) Reply {
	w, err := a.remote.TaskWorkspace(a.ctx, task)
	if err != nil {
		return reply(err)
	}
	return reply(w.AddTask(task))
}

// SaveTask 把名为 name 的任务换成 task，换名字、换路径都会重新校验
func (a *App) SaveTask(name string, task tasks.Task) Reply {
	w, err := a.remote.TaskWorkspace(a.ctx, task)
	if err != nil {
		return reply(err)
	}
	if a.scheduler != nil {
		return reply(a.scheduler.SaveTask(w, name, task))
	}
	return reply(w.SaveTask(name, task))
}

// DeleteTask 删掉一条任务；removeArchive 为真时同时删除归档
func (a *App) DeleteTask(name string, removeArchive bool) Reply {
	if a.scheduler != nil {
		return reply(a.scheduler.DeleteTask(name, removeArchive))
	}
	return reply(a.remote.Workspace().DeleteTask(name, removeArchive))
}

// StartBackup 起一个备份作业，成功时带作业号，进度和结果看事件
func (a *App) StartBackup(name, password string) JobReply {
	if a.scheduler != nil {
		return startJob(a.scheduler.StartBackup(name, password))
	}
	return startJob(a.remote.StartBackup(name, password))
}

// StartVerify 起一个校验作业，成功时带作业号
func (a *App) StartVerify(archive, password string) JobReply {
	return startJob(a.remote.Workspace().StartVerify(archive, password))
}

// StartRepositoryRestore 起一个仓库还原作业
func (a *App) StartRepositoryRestore(path, versionID string, opts manager.RepositoryRestoreOptions) JobReply {
	return startJob(a.remote.StartRepositoryRestore(path, repository.VersionID(versionID), opts))
}

// StartRepositoryVerify 起一个仓库版本校验作业
func (a *App) StartRepositoryVerify(path, versionID, password string) JobReply {
	return startJob(a.remote.StartRepositoryVerify(path, repository.VersionID(versionID), password))
}

// StartRestore 起一个还原作业，only 为空时还原整份归档。conflict 取 backup.Conflict 的值：
// 0 目标非空就拒绝，1 覆盖，2 跳过，3 另存新名字
func (a *App) StartRestore(archive, dst, password string, conflict int, only []string) JobReply {
	return startJob(a.remote.Workspace().StartRestore(archive, dst, password, backup.Conflict(conflict), only))
}

// CancelJob 请作业停下来
func (a *App) CancelJob(id string) Reply {
	return reply(a.remote.Workspace().Cancel(id))
}

// GetJobs 返回当前账号或游客的作业快照，界面重载后恢复用
func (a *App) GetJobs() []manager.Snapshot {
	return a.remote.Workspace().Snapshots()
}

// OpenLocalRepository 从指定目录读取已提交的版本
func (a *App) OpenLocalRepository(path string) RepositoryReply {
	local, err := repository.OpenLocal(path)
	if err != nil {
		return RepositoryReply{Reply: reply(err)}
	}
	versions, err := local.ListVersions(a.ctx)
	return RepositoryReply{Reply: reply(err), Path: local.Path(), Versions: versions}
}

// PreviewRetention 预演现在成功备份一次后会到期的版本，不初始化或修改仓库
func (a *App) PreviewRetention(path string, policy repository.Retention) RepositoryReply {
	if err := policy.Validate(); err != nil {
		return RepositoryReply{Reply: reply(err)}
	}
	var r RepositoryReply
	if strings.HasPrefix(path, "https://") {
		r = a.OpenRemoteRepository(path)
	} else {
		r = a.OpenLocalRepository(path)
		if r.Code != 0 {
			if entries, err := os.ReadDir(path); err == nil && len(entries) == 0 {
				return RepositoryReply{Path: path, Versions: []repository.VersionInfo{}}
			}
		}
	}
	if r.Code != 0 {
		return r
	}
	now := time.Now()
	// 预览假设下一次备份成功，先给它占一个名额。比如只留两版，现有版本就只能保留最新的一版
	versions := append([]repository.VersionInfo{{CreatedAt: now}}, r.Versions...)
	expired, err := policy.Expired(versions, now)
	return RepositoryReply{Reply: reply(err), Path: path, Versions: expired}
}

// InspectArchive 只读公共头，返回是否加密和归档大小
func (a *App) InspectArchive(archive string) ArchiveInfoReply {
	info, err := backup.Inspect(archive)
	if err != nil {
		return ArchiveInfoReply{Reply: reply(err)}
	}
	return ArchiveInfoReply{Encrypted: info.Encrypted, Size: info.Size}
}

// BrowseArchive 读出归档清单；作业运行时不读，避免 Windows 上占用归档
func (a *App) BrowseArchive(archive, password string) RecordsReply {
	return recordsReply(manager.BrowseArchive(archive, password))
}

// DeleteRepositoryVersion 删除指定仓库版本，远端操作使用当前登录会话
func (a *App) DeleteRepositoryVersion(path, versionID, password string) RepositoryDeleteReply {
	result, err := a.remote.DeleteRepositoryVersion(path, repository.VersionID(versionID), password)
	return RepositoryDeleteReply{Reply: reply(err), ID: result.ID, Warning: result.Warning}
}

// BrowseRepository 读出仓库指定版本的文件清单
func (a *App) BrowseRepository(path, versionID, password string) RecordsReply {
	return recordsReply(a.remote.BrowseRepository(path, repository.VersionID(versionID), password))
}

func recordsReply(records []backup.Record, err error) RecordsReply {
	if err != nil {
		return RecordsReply{Reply: reply(err)}
	}
	out := make([]ArchiveRecord, 0, len(records))
	for _, r := range records {
		out = append(out, ArchiveRecord{Path: r.Path, Kind: int(r.Kind), Size: r.Size, ModTime: r.ModTime.Format(time.RFC3339Nano)})
	}
	return RecordsReply{Records: out}
}

// startJob 把 (作业号, 错误) 折成返回值
func startJob(id string, err error) JobReply {
	if err != nil {
		return JobReply{Reply: reply(err)}
	}
	return JobReply{JobID: id}
}

// OpenFolder 打开配置文件所在的文件夹
//
//nolint:gosec // 系统文件管理器命令固定，目录只作为独立参数传递，不经过 shell
func (a *App) OpenFolder(path string) Reply {
	if path == "" {
		return reply(errs.New(errs.InvalidArgument))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return reply(err)
	}
	root, err := manager.ConfigDirPath()
	if err != nil {
		return reply(err)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return reply(errs.New(errs.InvalidArgument))
	}
	dir := filepath.Dir(abs)
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	case "linux":
		cmd = exec.Command("xdg-open", dir)
	default:
		return reply(errs.Newf(errs.UnsupportedVersion, "opening folders is not supported on %s", goruntime.GOOS))
	}
	if err := cmd.Run(); err != nil {
		return reply(errs.Wrapf(err, errs.IO, "open folder"))
	}
	return Reply{}
}

// PickFolder 弹系统的目录选择框，用户取消时是空串
func (a *App) PickFolder(title string) string {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: title})
	if err != nil {
		return ""
	}
	return dir
}

// PickArchive 弹系统的归档选择框，只认 .dbkp，用户取消时是空串
func (a *App) PickArchive(title string) string {
	file, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   title,
		Filters: []runtime.FileFilter{{DisplayName: "备份归档 (*.dbkp)", Pattern: "*.dbkp"}},
	})
	if err != nil {
		return ""
	}
	return file
}
