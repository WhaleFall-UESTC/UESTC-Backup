<script setup lang="ts">
import { computed } from 'vue'
import type { Task } from '../api'
import { canSaveScheduleCredential, scheduleStatus, unlockHint } from '../store/tasks'
import type { TargetKind } from '../task-target'

// 自动运行面板：定时周期和实时开关。口令提示定时和实时共用，只对需要口令的任务显示；
// unlocked 是这个任务现在有没有可用的自动备份口令，没有就提醒先手动备份
const props = defineProps<{ kind: TargetKind; encrypted: boolean; countRetention: boolean; saved: Task | null; unlocked: boolean }>()
const interval = defineModel<string>('interval', { required: true })
const realtime = defineModel<boolean>('realtime', { required: true })

const needsPassword = computed(() => props.kind !== 'archive' || props.encrypted)
</script>

<template>
  <div class="card panel">
    <div class="panel-title">自动运行</div>
    <p v-if="kind === 'archive'" class="hint">定时备份仅适用于增量仓库。</p>
    <div v-else class="form-row auto-row">
      <label for="ed-interval">备份周期</label>
      <div class="field">
        <select id="ed-interval" v-model="interval" class="select">
          <option value="">停用</option>
          <option value="hour">每小时</option>
          <option value="day">每天</option>
          <option value="week">每周</option>
        </select>
        <template v-if="interval">
          <span class="hint">应用打开时才会执行。</span>
          <span v-if="saved" class="hint">下次定时备份 {{ scheduleStatus(saved) }}</span>
        </template>
      </div>
    </div>
    <div class="form-row auto-row">
      <span class="form-label">实时备份</span>
      <div class="field">
        <label class="check-row top"><input v-model="realtime" type="checkbox" />文件变化时备份</label>
        <template v-if="realtime">
          <span class="hint">应用运行期间，源目录里的变化停下约 10 秒后自动备份，两次之间至少隔一分钟。打开开关时不会立刻备份；应用没开时的变化要等下一次变化或定时计划。</span>
          <span v-if="kind === 'archive'" class="hint">每次都会覆盖同一份归档，旧的那份不保留。</span>
          <span v-if="countRetention" class="hint">实时备份会产生很多版本，保留最近 N 版时旧版本很快会被淘汰。</span>
        </template>
      </div>
    </div>
    <div v-if="(interval || realtime) && needsPassword && !unlocked" class="alert tone-warn auto-alert" role="alert">
      <svg class="ico"><use href="#i-alert-triangle" /></svg>
      <div>{{ unlockHint }}</div>
    </div>
    <p v-if="(interval || realtime) && needsPassword" class="hint">
      {{ canSaveScheduleCredential ? '手动备份成功后，口令将保存到 Windows 凭据管理器，供定时和实时备份使用。' : '每次打开应用后需先手动备份一次。' }}
    </p>
  </div>
</template>

<style scoped>
.auto-alert {
  margin-top: 12px;
}
.auto-row {
  margin-top: 12px;
}
.auto-row > label {
  display: flex;
  align-items: center;
  height: 40px;
  padding-top: 0;
}
.auto-row > .field {
  margin-top: 0;
}
</style>
