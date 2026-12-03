<script setup lang="ts">
import { computed, ref } from 'vue'
import { currentPage } from '../store/nav'

const tabs = [
  { key: 'basic', label: '基本' },
  { key: 'source', label: '源', wide: true },
  { key: 'target', label: '目标' },
  { key: 'schedule', label: '计划' },
  { key: 'options', label: '选项' },
] as const

const index = ref(0)
const tab = computed(() => tabs[index.value])
const last = computed(() => index.value === tabs.length - 1)

const name = ref('')
const algo = ref<'none' | 'lz77' | 'huffman'>('lz77')
const encrypted = ref(false)

// 字段后面跟的错误，改输入就收掉
const errors = ref<Record<string, string>>({})

function clearError(key: string) {
  delete errors.value[key]
}

function goTo(k: number) {
  index.value = k
}

function prev() {
  if (index.value === 0) currentPage.value = 'home'
  else index.value--
}

function next() {
  if (!last.value) index.value++
}
</script>

<template>
  <section class="page">
    <header class="editor-header">
      <div class="editor-head">
        <p>新建任务</p>
      </div>
      <ol class="stepper">
        <li v-for="(t, k) in tabs" :key="t.key" :class="{ done: k < index, current: k === index }">
          <button type="button" class="step" @click="goTo(k)">
            <span class="node">
              <svg v-if="k < index" class="ico sm"><use href="#i-check" /></svg>
              <template v-else>{{ k + 1 }}</template>
            </span>
            <span class="lbl">{{ t.label }}</span>
          </button>
        </li>
      </ol>
    </header>

    <form autocomplete="off" @submit.prevent>
      <section v-show="tab.key === 'basic'" class="editor-body">
        <h2 class="page-title">基本设置</h2>
        <div v-show="encrypted" class="alert tone-info">
          <svg class="ico"><use href="#i-lock" /></svg>
          <div>归档会加密。口令在每次运行时输入，任务里不保存。</div>
        </div>
        <div class="form">
          <div class="form-row">
            <label for="ed-name">任务名称<sup>*</sup></label>
            <div class="field">
              <input
                id="ed-name"
                v-model="name"
                class="input"
                :class="{ invalid: !!errors.name }"
                placeholder="例如：我的文档"
                @input="clearError('name')"
              />
              <span v-show="errors.name" class="field-error">{{ errors.name }}</span>
            </div>
          </div>
          <div class="form-row">
            <span class="form-label">压缩算法</span>
            <div class="segmented pill">
              <label><input v-model="algo" type="radio" value="none" />不压缩</label>
              <label><input v-model="algo" type="radio" value="lz77" />LZ77</label>
              <label><input v-model="algo" type="radio" value="huffman" />Huffman</label>
            </div>
          </div>
          <div class="form-row">
            <span class="form-label">加密</span>
            <label class="check-row top"><input v-model="encrypted" type="checkbox" />归档加密</label>
          </div>
        </div>
      </section>

      <section v-show="tab.key === 'schedule'" class="editor-body">
        <h2 class="page-title">计划</h2>
        <div class="card panel">
          <div class="panel-title">自动运行</div>
          <p class="hint">定时备份还没有做。任务建好以后，在首页点“立即备份”。</p>
          <div class="schedule-summary"><span>任务不会自动运行。</span><span>每次备份都覆盖同一份归档。</span></div>
        </div>
      </section>

      <section v-show="tab.key === 'options'" class="editor-body">
        <h2 class="page-title">选项</h2>
        <div class="card panel">
          <div class="panel-title">保留策略</div>
          <p class="hint">保留策略还没有做。现在每次备份都覆盖同一个归档，没有历史版本可以淘汰。</p>
        </div>
      </section>
    </form>

    <div class="editor-foot">
      <button type="button" class="btn secondary" @click="prev">
        <svg class="ico sm"><use href="#i-arrow-left" /></svg>{{ index === 0 ? '返回' : '上一步' }}
      </button>
      <button type="button" class="btn primary" @click="next">
        <template v-if="last"><svg class="ico sm"><use href="#i-save" /></svg>保存</template>
        <template v-else>继续<svg class="ico sm"><use href="#i-arrow-right" /></svg></template>
      </button>
    </div>
  </section>
</template>
