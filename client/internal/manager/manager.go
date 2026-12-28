package manager

import (
	"os"
	"path/filepath"
	"sync"

	"client/internal/errs"
	"client/internal/repository"
	"client/internal/tasks"
)

// configDir 返回界面的配置目录，任务文件、运行记录、设置都在这里，不跟着当前目录走；测试里换成临时目录
var configDir = func() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "UESTC-Backup"), nil
}

// tasksMu 把任务文件的读改写串起来，并发的调用不会互相覆盖
var tasksMu sync.Mutex

// TasksPath 返回任务文件的全路径
func TasksPath() (string, error) {
	return Workspace{}.TasksPath()
}

// TasksPath 返回当前空间的任务文件路径
func (w Workspace) TasksPath() (string, error) {
	return w.path("tasks.json")
}

// ListTasks 读出全部任务；还没有任务文件时是空列表
func ListTasks() ([]tasks.Task, error) {
	return Workspace{}.ListTasks()
}

// ListTasks 仅访问所选空间的任务
func (w Workspace) ListTasks() ([]tasks.Task, error) {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	path, err := w.TasksPath()
	if err != nil {
		return nil, err
	}
	return tasks.Load(path)
}

// AddTask 新增一条任务并落盘，名字重复报错
func AddTask(t tasks.Task) error {
	return Workspace{}.AddTask(t)
}

// AddTask 允许不同账号使用相同的任务名
func (w Workspace) AddTask(t tasks.Task) error {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	return w.rewriteTasks(t, func(list []tasks.Task) ([]tasks.Task, error) {
		return tasks.Add(list, t)
	})
}

// SaveTask 把名为 name 的任务换成 t，换名字、换源目录或换归档路径都会重新校验；任务不存在报错
func SaveTask(name string, t tasks.Task) error {
	return Workspace{}.SaveTask(name, t)
}

// SaveTask 按当前账号下的原任务名更新
func (w Workspace) SaveTask(name string, t tasks.Task) error {
	return w.saveTask(name, t, nil)
}

func (w Workspace) saveTask(name string, t tasks.Task, discard func(tasks.Task) error) error {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	return w.rewriteTasks(t, func(list []tasks.Task) ([]tasks.Task, error) {
		previous := tasks.Find(list, name)
		if previous < 0 || discard == nil {
			return tasks.Update(list, name, t)
		}
		old := list[previous]
		updated, err := tasks.Update(list, name, t)
		if err != nil {
			return nil, err
		}
		current := updated[previous]
		if old.Schedule != nil && (current.Schedule == nil || targetForSchedule(current) != targetForSchedule(old)) {
			return updated, discard(old)
		}
		return updated, nil
	})
}

// DeleteTask 删掉一条任务并落盘；removeArchive 为真时再删归档，归档不存在视为成功
func DeleteTask(name string, removeArchive bool) error {
	return Workspace{}.DeleteTask(name, removeArchive)
}

// DeleteTask 只按当前账号的任务配置查找待删除的归档
func (w Workspace) DeleteTask(name string, removeArchive bool) error {
	return w.deleteTask(name, removeArchive, nil)
}

func (w Workspace) deleteTask(name string, removeArchive bool, discard func(tasks.Task) error) error {
	tasksMu.Lock()
	defer tasksMu.Unlock()
	path, err := w.TasksPath()
	if err != nil {
		return err
	}
	list, err := tasks.Load(path)
	if err != nil {
		return err
	}
	i := tasks.Find(list, name)
	if i < 0 {
		return errs.Newf(errs.InvalidArgument, "task %q not found", name)
	}
	if removeArchive && list[i].TargetKind != tasks.TargetArchive {
		return errs.Newf(errs.InvalidArgument, "只能随单文件任务删除归档")
	}
	if discard != nil && list[i].Schedule != nil {
		if err := discard(list[i]); err != nil {
			return err
		}
	}
	archive := list[i].Destination
	list = append(list[:i], list[i+1:]...)
	if err := saveTasks(path, list); err != nil {
		return err
	}
	// 先落盘任务删除，归档删除失败也不会让任务列表继续引用它
	if removeArchive {
		if err := os.Remove(archive); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// rewriteTasks 读出任务文件，交给 alter 改，再写回去；配置目录不存在就先建
func (w Workspace) rewriteTasks(t tasks.Task, alter func([]tasks.Task) ([]tasks.Task, error)) error {
	if t.TargetKind == "" || t.TargetKind == tasks.TargetArchive {
		if _, _, err := SplitArchivePath(t.Destination); err != nil {
			return err
		}
	}
	path, err := w.TasksPath()
	if err != nil {
		return err
	}
	list, err := tasks.Load(path)
	if err != nil {
		return err
	}
	if list, err = alter(list); err != nil {
		return err
	}
	task := list[tasks.Find(list, t.Name)]
	if task.TargetKind == tasks.TargetLocal {
		if err := os.MkdirAll(task.Destination, 0o700); err != nil {
			return errs.Wrapf(err, errs.InvalidArgument, "无法创建本地仓库目录").At(task.Destination)
		}
		if _, err := repository.InitLocal(task.Destination); err != nil {
			return errs.Wrapf(err, errs.InvalidArgument, "无法初始化本地仓库").At(task.Destination)
		}
	}
	return saveTasks(path, list)
}

func saveTasks(path string, list []tasks.Task) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return tasks.Save(path, list)
}
