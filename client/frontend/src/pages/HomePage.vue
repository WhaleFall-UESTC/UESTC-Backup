<script setup lang="ts">
import { computed } from 'vue'
import { tasks, taskQuery } from '../store/tasks'
import { currentPage } from '../store/nav'
import TaskCard from '../components/TaskCard.vue'

const shown = computed(() => {
  const q = taskQuery.value.trim().toLowerCase()
  if (!q) return tasks.value
  return tasks.value.filter((t) => [t.name, t.source, t.destination].some((s) => s.toLowerCase().includes(q)))
})
</script>

<template>
  <section class="page">
    <div class="entry-grid">
      <div
        class="card entry hoverable"
        role="link"
        tabindex="0"
        @click="currentPage = 'editor'"
        @keydown.enter="currentPage = 'editor'"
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

    <template v-if="tasks.length">
      <div class="list-head">
        <h2>我的任务</h2>
        <div class="list-tools">
          <div class="search">
            <svg class="ico sm"><use href="#i-search" /></svg>
            <input v-model="taskQuery" class="input" placeholder="搜索任务…" autocomplete="off" aria-label="搜索任务" />
          </div>
        </div>
      </div>

      <div v-if="shown.length" class="tasks">
        <TaskCard v-for="t in shown" :key="t.name" :task="t" />
      </div>
      <div v-else class="card no-matches">没有匹配“{{ taskQuery.trim() }}”的任务</div>
    </template>

    <div v-else class="card fallback">
      <div class="empty-icon"><svg class="ico"><use href="#i-archive" /></svg></div>
      <div>
        <h3>还没有任务</h3>
        <p>先建一个，告诉它备份哪个目录、归档放在哪。</p>
      </div>
      <span class="btn primary" role="link" tabindex="0" @click="currentPage = 'editor'">
        <svg class="ico sm"><use href="#i-plus" /></svg>新建一个
      </span>
    </div>
  </section>
</template>
