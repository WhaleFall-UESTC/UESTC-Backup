package main

import "client/internal/errs"

// RecreateLocalRepository 在确认后建仓并启动手动备份
func (a *App) RecreateLocalRepository(id, destination, password string, saveCredential bool) JobReply {
	if a.scheduler == nil {
		return startJob("", errs.ErrInvalidArgument)
	}
	return startJob(a.scheduler.RecreateLocalRepository(id, destination, password, saveCredential))
}
