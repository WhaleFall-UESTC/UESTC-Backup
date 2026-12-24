package manager

import (
	"sync"

	"client/internal/backup"
	"client/internal/errs"
)

// browseMu 让浏览归档和启动作业互斥，避免 Windows 上归档被读取时又被备份覆盖
var browseMu sync.Mutex

// BrowseArchive 读出归档清单；有作业运行时拒绝浏览
func BrowseArchive(archive, password string) ([]backup.Record, error) {
	browseMu.Lock()
	defer browseMu.Unlock()

	if err := runningJobError(); err != nil {
		return nil, err
	}
	return backup.Browse(archive, password)
}

func runningJobError() error {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	for _, j := range jobs {
		if j.state == StateRunning {
			return errs.Newf(errs.JobBusy, "job %s is still running", j.id)
		}
	}
	return nil
}
