import { account, clearAccount, type Profile } from '../store/account'
import * as app from '../../wailsjs/go/main/App'
import type { main, manager, repository, tasks } from '../../wailsjs/go/models'

// errs 的类别码，数值后端定死了，前端只拿来区分情况，不去匹配错误文字
export const ErrCode = {
  NotArchive: 1,
  UnsupportedVersion: 2,
  Corrupted: 3,
  SourceChanged: 4,
  IO: 5,
  InvalidArgument: 6,
  TargetNotEmpty: 7,
  WrongPassword: 8,
  PartialBackup: 9,
  JobBusy: 10,
  RemoteLoginRequired: 11,
  LocalRepositoryMissing: 12,
} as const

export type Task = tasks.Task
export type VersionInfo = repository.VersionInfo
export type RepositoryRestoreOptions = manager.RepositoryRestoreOptions
export type Snapshot = manager.Snapshot
export type JobResult = manager.Result
export type SkipInfo = manager.SkipInfo
export type RunRecord = manager.RunRecord
export type Settings = manager.Settings

export interface SettingsInfo {
  settings: Settings
  tasks_path: string
  history_path: string
}

export interface AppInfo {
  version: string
  os: string
  arch: string
  config_dir: string
  home_dir: string
}

export interface ArchiveInfo {
  encrypted: boolean
  size: number
}

export interface ArchiveRecord {
  path: string
  kind: number
  size: number
  mod_time: string
}

// 绑定层把错误折进返回值的 code 里，非 0 就是失败；Promise 本身不会被拒绝
export class ApiError extends Error {
  code: number

  constructor(code: number, message?: string) {
    super(message ?? '未知错误')
    this.code = code
  }
}

export async function listTasks(): Promise<main.TasksReply> {
  const r = await app.ListTasks()
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r
}

export async function listHistory(): Promise<RunRecord[]> {
  const r = await app.ListHistory()
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.history
}

export async function getSettings(): Promise<SettingsInfo> {
  const r = await app.GetSettings()
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return { settings: r.settings, tasks_path: r.tasks_path, history_path: r.history_path }
}

export async function saveSettings(settings: Settings): Promise<void> {
  const r = await app.SaveSettings(settings)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function getAppInfo(): Promise<AppInfo> {
  const r = await app.GetAppInfo()
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return { version: r.version, os: r.os, arch: r.arch, config_dir: r.config_dir, home_dir: r.home_dir }
}

export async function openFolder(path: string): Promise<void> {
  const r = await app.OpenFolder(path)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function inspectArchive(path: string): Promise<ArchiveInfo> {
  const r = await app.InspectArchive(path)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return { encrypted: r.encrypted, size: r.size }
}

export async function openLocalRepository(path: string): Promise<main.RepositoryReply> {
  const r = await app.OpenLocalRepository(path)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r
}

export async function openRemoteRepository(target: string): Promise<main.RepositoryReply> {
  const r = await app.OpenRemoteRepository(target)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r
}

export async function deleteRepositoryVersion(path: string, id: string, password: string) {
  const r = await app.DeleteRepositoryVersion(path, id, password)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function previewRetention(path: string, policy: repository.Retention) {
  const r = await app.PreviewRetention(path, policy)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.versions ?? []
}

export async function registerRemote(username: string, email: string, phone: string, password: string) {
  const r = await app.RegisterRemote(username, email, phone, password)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

let accountAction = 0

export async function restoreAccount() {
  const action = accountAction
  // 启动时恢复登录可能很慢。如果等待期间用户主动登录或退出，就丢弃这次恢复结果
  const r = await app.GetAccount()
  if (action !== accountAction || r.code === ErrCode.RemoteLoginRequired) return
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  if (r.targets?.length) account.value = { profile: r.profile, targets: r.targets }
}

export async function loginRemote(username: string, password: string) {
  const action = ++accountAction
  const r = await app.LoginRemote(username, password)
  if (action !== accountAction) return
  if (r.code !== 0) {
    clearAccount()
    throw new ApiError(r.code, r.message)
  }
  account.value = { profile: r.profile, targets: r.targets ?? [] }
}

export function guestTaskCount(): Promise<number> {
  return app.GuestTaskCount()
}

export async function mergeGuestTasks(target: string) {
  const r = await app.MergeGuestTasks(target)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function updateProfile(profile: Profile) {
  // 先记住发起保存的账号对象。等待期间若切换账号，返回的资料不能覆盖新用户
  const session = account.value
  const r = await app.UpdateProfile(profile)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  if (session && session === account.value) account.value = { ...session, profile: r.profile }
}

export async function listRemoteRepositories() {
  const session = account.value
  const r = await app.ListRemoteRepositories()
  if (session === account.value && r.code === ErrCode.RemoteLoginRequired) clearAccount()
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  if (session && session === account.value) account.value = { ...session, targets: r.targets ?? [] }
  return r.targets ?? []
}

export async function logoutRemote() {
  const action = ++accountAction
  const r = await app.LogoutRemote()
  if (action !== accountAction) return
  // 本机已退出，即使服务器暂时收不到注销请求，界面也要回到游客状态
  clearAccount()
  if (r.code !== 0 && r.code !== ErrCode.RemoteLoginRequired) throw new ApiError(r.code, r.message)
}

export async function browseArchive(path: string, password: string): Promise<ArchiveRecord[]> {
  const r = await app.BrowseArchive(path, password)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.records ?? []
}

export async function startBackup(task: Task, password: string, saveCredential: boolean): Promise<string> {
  const r = saveCredential
    ? await app.StartBackupWithScheduleCredential(task.id, password)
    : await app.StartBackup(task.name, password)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.job_id ?? ''
}

export async function recreateLocalRepository(task: Task, password: string, saveCredential: boolean): Promise<string> {
  const r = await app.RecreateLocalRepository(task.id, task.destination, password, saveCredential)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.job_id ?? ''
}

export async function revokeScheduleCredential(id: string): Promise<void> {
  const r = await app.RevokeScheduleCredential(id)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function browseRepository(path: string, version: string, password: string): Promise<ArchiveRecord[]> {
  const r = await app.BrowseRepository(path, version, password)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.records ?? []
}

export async function startRepositoryVerify(path: string, version: string, password: string): Promise<string> {
  const r = await app.StartRepositoryVerify(path, version, password)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.job_id ?? ''
}

export async function startRepositoryRestore(path: string, version: string, opts: RepositoryRestoreOptions): Promise<string> {
  const r = await app.StartRepositoryRestore(path, version, opts)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.job_id ?? ''
}

export async function startRestore(archive: string, dst: string, password: string, conflict: number, only: string[]): Promise<string> {
  const r = await app.StartRestore(archive, dst, password, conflict, only)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.job_id ?? ''
}

export async function startVerify(archive: string, password: string): Promise<string> {
  const r = await app.StartVerify(archive, password)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.job_id ?? ''
}

export async function cancelJob(id: string): Promise<void> {
  const r = await app.CancelJob(id)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function archivePath(source: string, dir: string, file: string): Promise<string> {
  const r = await app.ArchivePath(source, dir, file)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
  return r.path
}

export function splitArchivePath(path: string): Promise<main.ArchivePathReply> {
  return app.SplitArchivePath(path)
}

export async function addTask(task: Task): Promise<void> {
  const r = await app.AddTask(task)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function saveTask(name: string, task: Task): Promise<void> {
  const r = await app.SaveTask(name, task)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function deleteTask(name: string, removeArchive: boolean): Promise<void> {
  const r = await app.DeleteTask(name, removeArchive)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

export async function openPath(path: string): Promise<void> {
  const r = await app.OpenPath(path)
  if (r.code !== 0) throw new ApiError(r.code, r.message)
}

// 目录选择框，用户取消时是空串
export function pickFolder(title: string): Promise<string> {
  return app.PickFolder(title)
}

export function pickArchive(title: string): Promise<string> {
  return app.PickArchive(title)
}

export function getJobs(): Promise<Snapshot[]> {
  return app.GetJobs()
}
