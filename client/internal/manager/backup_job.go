package manager

import (
	"context"

	"client/internal/backup"
	"client/internal/errs"
	"client/internal/tasks"
)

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
	return s.startBackupByName(name, password, backupRun{workspace: s.Workspace()})
}

// backupRun 是一次备份的来源信息。trigger 为 scheduled 或 realtime 时仓库必须已存在，准备失败也留一条运行记录；空的是手动
type backupRun struct {
	workspace     Workspace
	recreateLocal bool
	trigger       string
	claim         func() error
	onResult      func(tasks.Task, error, *Result)
}

func (s *RemoteSession) startBackupByName(name, password string, run backupRun) (string, error) {
	// 两个账号可以各有一个叫“照片”的任务。先选定发起者的任务列表，再在其中按名称查找
	list, err := run.workspace.ListTasks()
	if err != nil {
		return "", err
	}
	i := tasks.Find(list, name)
	if i < 0 {
		return "", errs.Newf(errs.InvalidArgument, "task %q not found", name)
	}
	return s.startTaskBackup(list[i], password, run)
}

func (s *RemoteSession) startTaskBackup(t tasks.Task, password string, run backupRun) (string, error) {
	algo, ok := taskAlgorithms[t.Algorithm]
	spec := jobSpec{workspace: run.workspace, kind: KindBackup, taskID: t.ID, task: t.Name, archive: t.Destination, trigger: "manual", claim: run.claim}
	if run.trigger != "" {
		spec.trigger = run.trigger
	}
	if !ok {
		return rejectBackup(spec, errs.Newf(errs.InvalidArgument, "task %q: unknown algorithm %q", t.Name, t.Algorithm))
	}
	if t.TargetKind == tasks.TargetLocal || t.TargetKind == tasks.TargetRemote {
		return s.startRepositoryBackup(t, algo, password, spec, run)
	}
	if _, _, err := SplitArchivePath(t.Destination); err != nil {
		return rejectBackup(spec, err)
	}
	if t.Encrypted && password == "" {
		return rejectBackup(spec, errs.Newf(errs.InvalidArgument, "task %q is encrypted, password is required", t.Name))
	}
	if err := tasks.Validate(t); err != nil {
		return rejectBackup(spec, err)
	}
	// 归档加没加密跟着任务标记走，没标记的任务不给口令，密文归档不会被悄悄换成明文
	if !t.Encrypted {
		password = ""
	}
	return start(spec, func(ctx context.Context, emit func(backup.Progress)) (*Result, error) {
		result, err := runBackup(ctx, t, algo, password, emit)
		if run.onResult != nil {
			run.onResult(t, err, result)
		}
		return result, err
	})
}

// rejectBackup 在非手动触发的备份准备失败时也留下一条失败结果，手动任务仍直接返回错误
func rejectBackup(spec jobSpec, err error) (string, error) {
	if spec.trigger == "manual" {
		return "", err
	}
	return start(spec, func(context.Context, func(backup.Progress)) (*Result, error) {
		return nil, err
	})
}
