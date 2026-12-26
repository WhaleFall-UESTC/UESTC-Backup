<script setup lang="ts">
import { onMounted, ref } from 'vue'
import * as api from '../api'
import type { Settings } from '../api'
import { loadSettings, settings } from '../store/settings'
import { notify } from '../store/notices'

const form = ref<Settings>({ ...settings.value })
const paths = ref({ tasks_path: '', history_path: '' })
const loading = ref(false)
const saving = ref(false)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    const info = await loadSettings()
    form.value = { ...info.settings }
    paths.value = {
      tasks_path: info.tasks_path,
      history_path: info.history_path,
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value) return
  saving.value = true
  error.value = ''
  const next = { ...form.value }
  try {
    await api.saveSettings(next)
    settings.value = next
    notify('ok', '设置已保存', '新任务和还原会使用这组默认值。')
  } catch (e) {
    form.value = { ...settings.value }
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    saving.value = false
  }
}

async function open(path: string) {
  try {
    await api.openFolder(path)
  } catch (e) {
    notify('fail', '文件夹打不开', e instanceof Error ? e.message : String(e))
  }
}

onMounted(load)
</script>

<template>
  <section class="page">
    <header class="settings-head">
      <h2>设置</h2>
    </header>

    <div v-if="error" class="alert tone-fail spaced-top">
      <svg class="ico"><use href="#i-x-circle" /></svg>
      <div>{{ error }}</div>
    </div>

    <div class="setting">
      <div class="setting-left">
        <h3>默认压缩算法</h3>
        <p>新建任务时预先选中的算法。</p>
      </div>
      <div class="setting-right">
        <select v-model="form.default_algorithm" class="select" :disabled="loading || saving" @change="save">
          <option value="lz77">LZ77</option>
          <option value="huffman">Huffman</option>
          <option value="none">不压缩</option>
        </select>
      </div>
    </div>

    <div class="setting">
      <div class="setting-left">
        <h3>还原时遇到已有的文件</h3>
        <p>还原向导里预先选中的处理办法。</p>
      </div>
      <div class="setting-right">
        <select v-model.number="form.restore_conflict" class="select" :disabled="loading || saving" @change="save">
          <option :value="2">跳过</option>
          <option :value="1">覆盖</option>
          <option :value="3">改名另存</option>
          <option :value="0">目标非空就停</option>
        </select>
      </div>
    </div>

    <div class="setting">
      <div class="setting-left">
        <h3>登录 Windows 后启动</h3>
        <p>登录 Windows 后自动启动 UESTC-Backup 并继续执行定时任务。</p>
      </div>
      <div class="setting-right">
        <input v-model="form.start_with_windows" type="checkbox" :disabled="loading || saving" @change="save" />
      </div>
    </div>

    <div class="setting">
      <div class="setting-left">
        <h3>关闭窗口时驻留托盘</h3>
        <p>关闭窗口后继续运行定时任务，可从系统托盘重新打开窗口。</p>
      </div>
      <div class="setting-right">
        <input v-model="form.minimize_to_tray" type="checkbox" :disabled="loading || saving" @change="save" />
      </div>
    </div>

    <div class="setting">
      <div class="setting-left">
        <h3>任务文件</h3>
        <p>任务都保存在这个文件里。</p>
      </div>
      <div class="setting-right">
        <div class="input-group">
          <input class="input" readonly tabindex="-1" :value="paths.tasks_path || '正在读取…'" />
          <button type="button" class="btn secondary" :disabled="!paths.tasks_path" @click="open(paths.tasks_path)">
            <svg class="ico sm"><use href="#i-external-link" /></svg>打开所在文件夹
          </button>
        </div>
      </div>
    </div>

    <div class="setting">
      <div class="setting-left">
        <h3>运行记录</h3>
        <p>历次运行的结果，只留最近 200 条。</p>
      </div>
      <div class="setting-right">
        <div class="input-group">
          <input class="input" readonly tabindex="-1" :value="paths.history_path || '正在读取…'" />
          <button type="button" class="btn secondary" :disabled="!paths.history_path" @click="open(paths.history_path)">
            <svg class="ico sm"><use href="#i-external-link" /></svg>打开所在文件夹
          </button>
        </div>
      </div>
    </div>
  </section>
</template>
