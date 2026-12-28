package tasks

import (
	"time"

	"client/internal/errs"
)

// Schedule 保存周期和最早尚未领取的触发时间
type Schedule struct {
	Interval string `json:"interval"`
	NextRun  int64  `json:"next_run"`
}

// Period 返回定时备份的固定间隔
func (s Schedule) Period() time.Duration {
	switch s.Interval {
	case "hour":
		return time.Hour
	case "day":
		return 24 * time.Hour
	case "week":
		return 7 * 24 * time.Hour
	default:
		return 0
	}
}

func (t Task) validateSchedule(kind TargetKind) error {
	if t.Schedule == nil {
		return nil
	}
	if kind == TargetArchive {
		return errs.Newf(errs.InvalidArgument, "单文件归档不支持定时备份")
	}
	if t.Schedule.Period() == 0 {
		return errs.Newf(errs.InvalidArgument, "备份周期必须为小时、天或周")
	}
	return nil
}

func (t *Task) setNextRun(previous Task) {
	if t.Schedule == nil {
		return
	}
	schedule := Schedule{Interval: t.Schedule.Interval}
	if previous.Schedule != nil && previous.Schedule.Interval == schedule.Interval &&
		previous.TargetKind == t.TargetKind && previous.Destination == t.Destination {
		schedule.NextRun = previous.Schedule.NextRun
	} else {
		schedule.NextRun = time.Now().Add(schedule.Period()).UnixMilli()
	}
	t.Schedule = &schedule
}
