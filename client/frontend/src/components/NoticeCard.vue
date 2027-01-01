<script setup lang="ts">
import { copyFullPath, displayPath } from '../display-path'
import { ref } from 'vue'
import type { Notice } from '../store/notices'
import { dismiss, dismissToast } from '../store/notices'

const props = defineProps<{ notice: Notice; floating?: boolean }>()

const icons = { ok: 'check-circle', warn: 'alert-triangle', fail: 'x-circle', cancel: 'minus-circle' } as const
const open = ref(false)

function close() {
  if (props.floating) dismissToast()
  else dismiss(props.notice.id)
}
</script>

<template>
  <div class="notice" :class="[`tone-${notice.kind}`, { floating: floating }]">
    <svg class="ico"><use :href="`#i-${icons[notice.kind]}`" /></svg>
    <div class="notice-body">
      <p class="notice-title">{{ notice.title }}</p>
      <p class="notice-text">{{ notice.text }}</p>
      <ul v-if="open && notice.excluded?.length" class="skip-list" aria-label="主动排除">
        <li v-for="path in notice.excluded" :key="path">
          <span class="path" @copy="copyFullPath($event, path)">{{ displayPath(path) }}</span>
          <span class="skip-reason">主动排除</span>
        </li>
      </ul>
      <ul v-if="open && notice.skips?.length" class="skip-list" aria-label="读取失败">
        <li v-for="s in notice.skips" :key="s.path">
          <span class="path" @copy="copyFullPath($event, s.path)">{{ displayPath(s.path) }}</span>
          <span class="skip-reason">{{ s.reason }}</span>
        </li>
      </ul>
    </div>
    <div class="notice-actions">
      <button v-if="notice.skips?.length || notice.excluded?.length" type="button" class="btn sm ghost" @click="open = !open">
        {{ open ? '收起' : '展开' }}
      </button>
      <button type="button" class="icon-btn sm" aria-label="关闭" @click="close">
        <svg class="ico sm"><use href="#i-x" /></svg>
      </button>
    </div>
  </div>
</template>
