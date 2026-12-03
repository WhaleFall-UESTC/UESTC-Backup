<script setup lang="ts">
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
      <ul v-if="open && notice.skips?.length" class="skip-list">
        <li v-for="s in notice.skips" :key="s.path">
          <span class="path">{{ s.path }}</span>
          <span class="skip-reason">{{ s.reason }}</span>
        </li>
      </ul>
    </div>
    <div class="notice-actions">
      <button v-if="notice.skips?.length" type="button" class="btn sm ghost" @click="open = !open">
        {{ open ? '收起' : '展开' }}
      </button>
      <button type="button" class="icon-btn sm" aria-label="关闭" @click="close">
        <svg class="ico sm"><use href="#i-x" /></svg>
      </button>
    </div>
  </div>
</template>
