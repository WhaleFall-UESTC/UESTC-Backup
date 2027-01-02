<script setup lang="ts">
import { computed, markRaw, watch } from 'vue'
import { account } from '../store/account'
import { openModal } from '../store/modal'
import { displayPath } from '../task-target'
import AccountDialog from './AccountDialog.vue'

const props = defineProps<{ fixed?: string }>()
const target = defineModel<string>({ required: true })

const selected = computed({
  get: () => account.value?.targets.indexOf(target.value) ?? -1,
  set: (index: number) => { target.value = account.value?.targets[index] ?? '' },
})

// 指定了原仓库就必须匹配，不能改用另一账号的仓库。没有指定时才自动选中唯一的目标
watch([() => account.value?.targets, () => props.fixed], ([targets, fixed]) => {
  if (!targets) target.value = ''
  else if (fixed) target.value = targets.includes(fixed) ? fixed : ''
  else if (!targets.includes(target.value)) target.value = targets.length === 1 ? targets[0] : ''
}, { immediate: true })
</script>

<template>
  <div class="form" @keydown.enter.stop>
    <div v-if="!account" class="input-group">
      <button type="button" class="btn primary" @click="openModal(markRaw(AccountDialog))">登录或注册</button>
    </div>
    <div v-else-if="fixed && !target" class="field-error">
      当前账号无权使用此仓库，请在左下角切换账号
    </div>
    <div v-else class="form-row">
      <label for="remote-repo">远端仓库</label>
      <div class="field">
        <select id="remote-repo" v-model="selected" class="input" :disabled="!!fixed || account.targets.length < 2">
          <option :value="-1" disabled>{{ account.targets.length ? '请选择仓库' : '当前账号没有可用仓库' }}</option>
          <option v-for="(path, index) in account.targets" :key="path" :value="index">{{ displayPath(path) }}</option>
        </select>
        <span class="hint">当前账号 · {{ account.profile.username }}</span>
      </div>
    </div>
  </div>
</template>
