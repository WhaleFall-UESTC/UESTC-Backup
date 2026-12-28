<script setup lang="ts">
import { computed, markRaw } from 'vue'
import { account } from '../store/account'
import { openModal } from '../store/modal'
import AccountDialog from './AccountDialog.vue'
import UserAvatar from './UserAvatar.vue'

const user = computed(() => account.value?.profile)
</script>

<template>
  <button type="button" class="account-card" :aria-label="user ? user.username + '，编辑账号资料' : '登录或注册'"
    @click="openModal(markRaw(AccountDialog))">
    <UserAvatar :value="user?.avatar" />
    <span class="identity">
      <strong>{{ user?.username || '登录或注册' }}</strong>
      <span>{{ user ? user.email || user.phone || '完善账号资料' : '当前仅显示游客任务' }}</span>
    </span>
    <svg class="ico sm" aria-hidden="true"><use href="#i-arrow-right" /></svg>
  </button>
</template>

<style scoped>
.account-card {
  margin: 0 12px 12px;
  padding: 10px 12px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 12px;
  display: flex;
  align-items: center;
  text-align: left;
  gap: 10px;
  cursor: pointer;
}
.account-card:hover { border-color: #cec6f7; background: var(--running); }
.identity { min-width: 0; flex: 1; }
.identity > * { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.identity span { color: var(--g600); font-size: 12px; line-height: 18px; }
.ico { color: var(--g400); }
</style>
