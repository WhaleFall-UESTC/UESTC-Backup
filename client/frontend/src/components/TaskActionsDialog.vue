<script setup lang="ts">
import type { Task } from '../api'
import { targetKind } from '../task-target'

defineProps<{ task: Task }>()
defineEmits<{ restore: []; delete: []; verify: []; history: []; close: [] }>()
</script>

<template>
  <div class="actions-dialog">
    <header>
      <h2 :title="task.name">{{ task.name }}</h2>
      <button type="button" class="icon-btn sm" aria-label="关闭" @click="$emit('close')">
        <svg class="ico sm"><use href="#i-x" /></svg>
      </button>
    </header>
    <section>
      <div class="action-group">
        <h4>操作</h4>
        <div class="action-grid">
          <button type="button" class="action" @click="$emit('restore')">
            <svg class="ico"><use href="#i-restore" /></svg>
            <span class="action-text"><template v-if="targetKind(task) === 'archive'"><strong>还原</strong><span>从这个任务的归档里找回文件。</span></template>
              <strong v-else>{{ targetKind(task) === 'remote_repository' ? '打开远端仓库' : '打开本地仓库' }}</strong></span>
          </button>
          <button type="button" class="action danger" @click="$emit('delete')">
            <svg class="ico"><use href="#i-trash" /></svg>
            <span class="action-text"><strong>删除</strong><span v-if="targetKind(task) === 'archive'">删除任务，并可选择删除归档文件。</span></span>
          </button>
        </div>
      </div>
      <div v-if="targetKind(task) === 'archive'" class="action-group">
        <h4>校验</h4>
        <div class="action-grid">
          <button type="button" class="action" @click="$emit('verify')">
            <svg class="ico"><use href="#i-shield" /></svg>
            <span class="action-text"><strong>校验备份</strong><span>检查归档是否完好。</span></span>
          </button>
        </div>
      </div>
      <div class="action-group">
        <h4>高级</h4>
        <div class="action-grid">
          <button type="button" class="action" @click="$emit('history')">
            <svg class="ico"><use href="#i-clock" /></svg>
            <span class="action-text"><strong>运行记录</strong><span>这个任务历次运行的结果。</span></span>
          </button>
        </div>
      </div>
    </section>
  </div>
</template>
