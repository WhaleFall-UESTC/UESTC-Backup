<script setup lang="ts">
import { ref } from 'vue'
import * as api from '../api'

const props = defineProps<{ fixed?: string }>()
const target = defineModel<string>({ required: true })
const saved = /^(https:\/\/[^/?#@]+)\/repos\/([a-z0-9][a-z0-9_-]{0,63})$/.exec(props.fixed ?? target.value)
const address = ref(saved?.[1] ?? '')
const username = ref('')
const password = ref('')
const certificate = ref<HTMLInputElement>()
const targets = ref<string[] | null>(null)
const busy = ref(false)
const error = ref('')

function requireLogin(message = '') {
  target.value = ''
  targets.value = null
  password.value = ''
  error.value = message
}

defineExpose({ requireLogin })

async function switchAccount() {
  requireLogin()
  username.value = ''
  busy.value = true
  try {
    await api.forgetRemote()
  } finally {
    busy.value = false
  }
}

async function connect() {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    if (targets.value) {
      targets.value = await api.listRemoteRepositories()
    } else {
      const file = certificate.value?.files?.[0]
      const pem = file ? await file.text() : ''
      if (file && !pem.trim()) throw new Error('证书文件为空')
      targets.value = await api.loginRemote(address.value.trim(), username.value, password.value, pem)
    }
    if (props.fixed) {
      if (!targets.value.includes(props.fixed)) throw new Error('当前账号无权使用任务指定的仓库，请换一个账号登录')
      target.value = props.fixed
    } else if (!targets.value.includes(target.value)) target.value = ''
  } catch (e) {
    requireLogin(e instanceof Error ? e.message : '无法读取远端仓库')
  } finally {
    password.value = ''
    busy.value = false
  }
}
</script>

<template>
  <div class="form" :aria-busy="busy" @keydown.enter.stop>
    <div class="form-row">
      <label for="remote-server">服务地址</label>
      <div class="field">
        <input id="remote-server" v-model="address" type="url" class="input" placeholder="https://backup.example:8443"
          :readonly="!!targets || !!fixed" :disabled="busy" autocomplete="off" @input="requireLogin()" />
        <span v-if="!targets && (fixed || target)" class="hint path">已保存的仓库 · {{ saved?.[2] ?? fixed ?? target }}</span>
      </div>
    </div>
    <div class="form-row">
      <label for="remote-user">账号</label>
      <div class="input-group">
        <input id="remote-user" v-model="username" class="input" :readonly="!!targets" :disabled="busy"
          autocomplete="off" @input="requireLogin()" />
        <button v-if="targets" type="button" class="btn secondary" :disabled="busy" @click="switchAccount">切换账号</button>
      </div>
    </div>
    <template v-if="!targets">
      <div class="form-row">
        <label for="remote-password">登录密码</label>
        <input id="remote-password" v-model="password" class="input" type="password" autocomplete="off" :disabled="busy"
          @keydown.enter.prevent="!$event.isComposing && connect()" />
      </div>
      <div class="form-row">
        <label for="remote-cert">信任证书</label>
        <div class="field">
          <input id="remote-cert" ref="certificate" type="file" accept=".crt,.pem" :disabled="busy" />
          <span class="hint">默认使用系统信任的证书。自签名服务请选择已核对的 server.crt。</span>
        </div>
      </div>
      <div class="form-actions end">
        <button type="button" class="btn secondary" :disabled="busy || !address.trim() || !username.trim() || !password" @click="connect">
          {{ busy ? '正在登录…' : '登录并列出仓库' }}
        </button>
      </div>
    </template>
    <div v-else class="form-row">
      <label for="remote-repo">远端仓库</label>
      <div class="input-group">
        <select id="remote-repo" v-model="target" class="input" :disabled="busy || !targets.length">
          <option disabled value="">{{ targets.length ? '请选择仓库' : '当前账号没有可用仓库' }}</option>
          <option v-for="url in targets" :key="url" :value="url">{{ url.split('/').pop() }}</option>
        </select>
        <button type="button" class="btn secondary" :disabled="busy" @click="connect">刷新</button>
      </div>
    </div>
    <span v-if="error" class="field-error" role="alert">{{ error }}</span>
  </div>
</template>
