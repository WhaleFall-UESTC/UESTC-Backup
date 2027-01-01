<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import * as api from '../api'
import type { Snapshot, Task } from '../api'
import { ApiError, ErrCode } from '../api'
import { activeTarget } from '../store/account'
import { displayPath, targetKind } from '../task-target'
import { displayPathError } from '../display-path'
import { loadTasks, savedSchedules, savesCredential, tasks, tasksError, taskQuery } from '../store/tasks'
import { currentPage, openEditor, openRestoreTask, openTaskHistory } from '../store/nav'
import { currentJob, lastJob, verifyJobs } from '../store/jobs'
import { notify } from '../store/notices'
import { openModal, closeModal } from '../store/modal'
import TaskCard from '../components/TaskCard.vue'
import TaskTable from '../components/TaskTable.vue'
import PasswordDialog from '../components/PasswordDialog.vue'
import TaskActionsDialog from '../components/TaskActionsDialog.vue'
import DeleteTaskDialog from '../components/DeleteTaskDialog.vue'
import MissingRepositoryDialog from '../components/MissingRepositoryDialog.vue'

const homeView = ref<'list' | 'details'>('list')
let credentialRefresh: number | undefined
onMounted(() => {
  credentialRefresh = window.setInterval(() => {
    if (savedSchedules.value.length) loadTasks().catch(() => {})
  }, 5000)
})
onUnmounted(() => window.clearInterval(credentialRefresh))

const shown = computed(() => {
  const q = taskQuery.value.trim().toLowerCase()
  if (!q) return tasks.value
  return tasks.value.filter((t) => [t.name, t.source, t.destination, displayPath(t.destination)].some((s) => s.toLowerCase().includes(q)))
})

// 输入法组合期间的 input 也要参与筛选，不能只等 v-model 提交
function updateTaskQuery(event: Event) {
  taskQuery.value = (event.target as HTMLInputElement).value
}

function busyTip() {
  notify('warn', '有作业正在进行', '等它结束再来。')
}

function retryTasks() {
  loadTasks().catch((e) => notify('fail', '任务文件读不出来', e instanceof Error ? e.message : String(e)))
}

async function askBackup(t: Task) {
  if (currentJob.value) {
    busyTip()
    return
  }
  const remote = targetKind(t) === 'remote_repository'
  if (targetKind(t) !== 'archive' || t.encrypted) {
    if (remote) {
      const owner = activeTarget.value
      if (!owner) return
      try {
        const targets = await api.listRemoteRepositories()
        if (owner !== activeTarget.value) return
        if (!targets.includes(t.destination)) {
          notify('warn', '当前账号无权使用此仓库', '请在左下角切换账号。')
          return
        }
      } catch (e) {
        if (owner !== activeTarget.value) return
        notify('fail', '无法连接远端仓库', e instanceof Error ? e.message : String(e))
        return
      }
    }
    openModal(PasswordDialog, {
      verb: '备份',
      task: t,
      onOk: (pw: string) => {
        closeModal()
        startBackup(t, pw)
      },
    })
  } else {
    startBackup(t, '')
  }
}

async function startBackup(t: Task, password: string, recreate = false) {
  const owner = activeTarget.value
  const start = recreate ? api.recreateLocalRepository : api.startBackup
  try {
    await start(t, password, savesCredential(t))
  } catch (e) {
    if (owner !== activeTarget.value) return
    if (e instanceof ApiError && e.code === ErrCode.JobBusy) {
      busyTip()
    } else if (!recreate && e instanceof ApiError && e.code === ErrCode.LocalRepositoryMissing) {
      openModal(MissingRepositoryDialog, {
        destination: t.destination,
        onConfirm: () => {
          closeModal()
          if (owner === activeTarget.value) void startBackup(t, password, true)
        },
      })
    } else {
      const message = e instanceof Error ? e.message : String(e)
      notify('fail', '备份失败', `「${t.name}」：${displayPathError(message)}`)
    }
  }
}

function askVerify(t: Task) {
  if (targetKind(t) !== 'archive') return
  if (currentJob.value) {
    busyTip()
    return
  }
  if (targetKind(t) === 'local_repository' || (targetKind(t) === 'archive' && t.encrypted)) {
    openModal(PasswordDialog, {
      verb: '校验',
      task: t,
      onOk: (pw: string) => {
        closeModal()
        startVerify(t, pw)
      },
    })
  } else {
    startVerify(t, '')
  }
}

function maybeRetryVerify(s: Snapshot | null) {
  if (!s || s.kind !== 'verify' || s.state === 'running') return
  const task = verifyJobs.get(s.id)
  if (!task) return
  verifyJobs.delete(s.id)
  if (s.state === 'failed' && s.result?.code === ErrCode.WrongPassword) {
    openModal(PasswordDialog, {
      verb: '校验',
      task,
      error: '口令不对，请重新输入',
      onOk: (pw: string) => {
        closeModal()
        startVerify(task, pw)
      },
    })
  }
}

watch(lastJob, maybeRetryVerify, { immediate: true })

async function startVerify(t: Task, password: string) {
  const owner = activeTarget.value
  try {
    const id = await api.startVerify(t.destination, password)
    if (owner !== activeTarget.value) return
    verifyJobs.set(id, t)
    maybeRetryVerify(lastJob.value)
  } catch (e) {
    if (owner !== activeTarget.value) return
    if (e instanceof ApiError && e.code === ErrCode.JobBusy) {
      busyTip()
    } else {
      notify('fail', '校验失败', `「${t.name}」：${e instanceof Error ? e.message : e}`)
    }
  }
}

function askMore(t: Task) {
  openModal(
    TaskActionsDialog,
    {
      task: t,
      onRestore: () => {
        closeModal()
        openRestoreTask(t.id)
      },
      onDelete: () => {
        closeModal()
        openModal(DeleteTaskDialog, { task: t })
      },
      onVerify: () => {
        closeModal()
        askVerify(t)
      },
      onHistory: () => {
        closeModal()
        openTaskHistory(t.id)
      },
    },
    true,
  )
}

function cancelRunning() {
  const j = currentJob.value
  if (!j) return
  api.cancelJob(j.id).catch((e: ApiError) => notify('fail', '取消失败', e.message))
}
</script>

<template>
  <section class="page">
    <div class="entry-grid">
      <div
        class="card entry hoverable"
        role="link"
        tabindex="0"
        @click="openEditor()"
        @keydown.enter="openEditor()"
      >
        <span class="entry-icon violet"><svg class="ico"><use href="#i-archive" /></svg></span>
        <span class="entry-text"><h2>备份</h2><p>把目录备份到指定的位置。</p></span>
        <span class="btn sm primary"><svg class="ico sm"><use href="#i-plus" /></svg>创建</span>
      </div>
      <div
        class="card entry hoverable"
        role="link"
        tabindex="0"
        @click="currentPage = 'restore'"
        @keydown.enter="currentPage = 'restore'"
      >
        <span class="entry-icon sky"><svg class="ico"><use href="#i-restore" /></svg></span>
        <span class="entry-text"><h2>还原</h2><p>从任意一份归档里找回文件。</p></span>
        <span class="btn sm secondary"><svg class="ico sm"><use href="#i-arrow-right" /></svg>开始</span>
      </div>
    </div>

    <div v-if="tasksError" class="card panel">
      <div class="panel-title">任务文件读不出来</div>
      <p class="error-text">{{ tasksError }}</p>
      <p class="hint">任务文件可能已损坏，修复后再重试。</p>
      <div class="form-actions end spaced-top">
        <button type="button" class="btn secondary" @click="retryTasks">重试</button>
      </div>
    </div>

    <template v-else-if="tasks.length">
      <div class="list-head">
        <h2>我的任务</h2>
        <div class="list-tools">
          <div class="search">
            <svg class="ico sm"><use href="#i-search" /></svg>
            <input v-model="taskQuery" class="input" placeholder="搜索任务…" autocomplete="off" aria-label="搜索任务" @input="updateTaskQuery" />
          </div>
          <div class="segmented" role="group" aria-label="视图">
            <button type="button" :class="{ active: homeView === 'list' }" @click="homeView = 'list'">
              <svg class="ico sm"><use href="#i-rows" /></svg>列表
            </button>
            <button type="button" :class="{ active: homeView === 'details' }" @click="homeView = 'details'">
              <svg class="ico sm"><use href="#i-list" /></svg>详情
            </button>
          </div>
        </div>
      </div>

      <TaskTable
        v-if="shown.length && homeView === 'details'"
        :tasks="shown"
        @backup="askBackup"
        @cancel="cancelRunning"
        @edit="(t: Task) => openEditor(t.name)"
        @more="askMore"
      />
      <div v-else-if="shown.length" class="tasks">
        <TaskCard v-for="t in shown" :key="t.id" :task="t" @backup="askBackup(t)" @cancel="cancelRunning" @edit="openEditor(t.name)" @more="askMore(t)" />
      </div>
      <div v-else class="card no-matches">没有匹配“{{ taskQuery.trim() }}”的任务</div>
    </template>

    <div v-else class="card fallback">
      <div class="empty-icon"><svg class="ico"><use href="#i-archive" /></svg></div>
      <div>
        <h3>还没有任务</h3>
        <p>先建一个，告诉它备份哪个目录、归档放在哪。</p>
      </div>
      <span class="btn primary" role="link" tabindex="0" @click="openEditor()">
        <svg class="ico sm"><use href="#i-plus" /></svg>新建一个
      </span>
    </div>
  </section>
</template>
