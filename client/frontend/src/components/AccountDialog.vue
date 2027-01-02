<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import * as api from '../api'
import { account, activeTarget } from '../store/account'
import { modalBusy, openModal } from '../store/modal'
import { notify } from '../store/notices'
import GuestTaskMergeDialog from './GuestTaskMergeDialog.vue'
import UserAvatar from './UserAvatar.vue'

const emit = defineEmits<{ close: [] }>()
const editing = computed(() => !!account.value)
const signup = ref(false)
const username = ref(account.value?.profile.username ?? '')
const email = ref(account.value?.profile.email ?? '')
const phone = ref(account.value?.profile.phone ?? '')
const avatar = ref(account.value?.profile.avatar || '😅')
const password = ref('')
const repeat = ref('')
const error = ref('')
const picker = ref<HTMLInputElement>()
const action = computed(() => editing.value ? '保存修改' : signup.value ? '注册并登录' : '登录')

function switchMode() {
  signup.value = !signup.value
  username.value = email.value = phone.value = password.value = repeat.value = error.value = ''
}

watch(editing, signedIn => {
  if (!signedIn) {
    signup.value = false
    error.value = '登录已过期，请重新登录'
  }
})

async function chooseImage(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (!['image/png', 'image/jpeg'].includes(file.type) || file.size > 5 * 1024 * 1024) {
    error.value = '请选择不超过 5 MB 的 PNG 或 JPEG 图片'
    return
  }
  modalBusy.value = true
  error.value = ''
  try {
    const image = await createImageBitmap(file)
    // 居中裁成正方形，再缩放为 192 像素的头像。JPEG 不支持透明区域，先铺白底
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 192
    const side = Math.min(image.width, image.height)
    const ctx = canvas.getContext('2d')!
    ctx.fillStyle = '#fff'
    ctx.fillRect(0, 0, 192, 192)
    ctx.drawImage(image, (image.width - side) / 2, (image.height - side) / 2, side, side, 0, 0, 192, 192)
    image.close()
    avatar.value = canvas.toDataURL('image/jpeg', 0.85)
  } catch {
    error.value = '无法读取图片，请换一张试试'
  } finally {
    modalBusy.value = false
  }
}

async function submit() {
  if (modalBusy.value) return
  const name = username.value.trim()
  if (!name || (!editing.value && !password.value)) {
    error.value = !name ? '请输入账号' : '请输入账号密码'
    return
  }
  // 登录时可以直接填邮箱或手机号，只有注册和修改资料时才要求用户名与联系方式分开
  if (editing.value || signup.value) {
    if (!email.value && !phone.value) {
      error.value = '请至少填写邮箱或手机号之一'
      return
    }
    if (name.includes('@') || /^\+?[1-9]\d{6,14}$/.test(name)) {
      error.value = '请使用区别于邮箱和手机号的用户名'
      return
    }
    if (phone.value && !/^\+?[1-9]\d{6,14}$/.test(phone.value)) {
      error.value = '请输入 7 至 15 位手机号，可包含 + 国家码'
      return
    }
  }
  if (signup.value && repeat.value !== password.value) {
    error.value = '两次输入的密码不一致'
    return
  }
  const saving = editing.value
  let created = false
  modalBusy.value = true
  error.value = ''
  try {
    if (saving) {
      await api.updateProfile({ username: name, email: email.value, phone: phone.value, avatar: avatar.value })
    } else {
      // 注册只创建账号，令牌由下一步登录取得。若登录失败，保留已注册的结果供用户直接重试
      if (signup.value) {
        await api.registerRemote(name, email.value, phone.value, password.value)
        signup.value = false
        created = true
      }
      await api.loginRemote(name, password.value)
    }
  } catch (e) {
    error.value = created ? '注册成功，请重新登录' : (e instanceof Error ? e.message : '操作失败，请重试')
    return
  } finally {
    modalBusy.value = false
  }
  emit('close')
  notify('ok', saving ? '已保存个人资料' : '已登录 ' + account.value?.profile.username)
  const target = activeTarget.value
  if (saving || !target) return
  try {
    const count = await api.guestTaskCount()
    if (count && target === activeTarget.value) openModal(GuestTaskMergeDialog, { count, target })
  } catch (e) {
    if (target === activeTarget.value) {
      notify('fail', '无法读取游客任务', e instanceof Error ? e.message : String(e))
    }
  }
}

async function logout() {
  modalBusy.value = true
  try {
    await api.logoutRemote()
    notify('ok', '已退出登录')
  } catch {
    notify('warn', '已退出本机账号', '服务端会话仍有效，将在到期后失效')
  } finally {
    modalBusy.value = false
    emit('close')
  }
}
</script>

<template>
  <form @submit.prevent="submit" @input="error = ''">
    <fieldset :disabled="modalBusy">
      <div class="heading">
        <h2>{{ editing ? '个人资料' : signup ? '注册账号' : '登录账号' }}</h2>
        <button v-if="!editing" type="button" class="link" @click="switchMode">
          {{ signup ? '已有账号？去登录' : '没有账号？去注册' }}
        </button>
      </div>
      <div v-if="editing" class="avatars">
        <UserAvatar class="preview" :value="avatar" />
        <div>
          <div class="choices">
            <button v-for="face in ['😅', '😎', '🐱', '🐶', '🐼', '🐳']" :key="face" type="button"
              :aria-label="'使用头像 ' + face" :aria-pressed="face === avatar" @click="avatar = face">{{ face }}</button>
          </div>
          <button type="button" class="link" @click="picker?.click()">上传图片</button>
          <input ref="picker" type="file" hidden accept="image/jpeg,image/png" @change="chooseImage" />
        </div>
      </div>
      <label class="field">
        {{ signup || editing ? '用户名' : '账号' }}
        <input v-model="username" class="input" required :maxlength="signup || editing ? 32 : undefined"
          :placeholder="signup || editing ? '最多 32 个字符' : '用户名、邮箱或手机号'" autocomplete="username" />
      </label>
      <template v-if="signup || editing">
        <label class="field">邮箱
          <input v-model.trim="email" type="email" class="input" maxlength="254" placeholder="name@example.com" autocomplete="email" />
        </label>
        <label class="field">手机号
          <input v-model.trim="phone" type="tel" class="input" maxlength="16" placeholder="输入手机号" autocomplete="tel" />
          <span class="hint">邮箱或手机号至少填写一项，均可用于登录</span>
        </label>
      </template>
      <template v-if="!editing">
        <label class="field">账号密码
          <input v-model="password" class="input" type="password" required
            :autocomplete="signup ? 'new-password' : 'current-password'" />
        </label>
        <label v-if="signup" class="field">确认密码
          <input v-model="repeat" class="input" type="password" required autocomplete="new-password" />
        </label>
      </template>
      <div v-if="error" role="alert" class="field-error">{{ error }}</div>
      <div class="modal-actions">
        <button v-if="editing" type="button" class="btn ghost logout" @click="logout">退出登录</button>
        <button type="button" class="btn secondary" @click="emit('close')">取消</button>
        <button type="submit" class="btn primary">{{ modalBusy ? '处理中…' : action }}</button>
      </div>
    </fieldset>
  </form>
</template>

<style scoped>
fieldset { min-width: 0; border: none; padding: 0; margin: 0; }
.heading, .avatars, .choices { display: flex; align-items: center; }
.heading { justify-content: space-between; }
.link, .choices button { cursor: pointer; border: 0; padding: 0; background: transparent; }
.link { color: var(--violet); font-weight: 600; font-size: 13px; }
.link:hover { text-decoration: underline; }
.avatars { gap: 18px; margin-top: 20px; }
.preview { width: 60px; height: 60px; font-size: 40px; }
.choices { gap: 5px; margin-bottom: 5px; }
.choices button { font-size: 20px; width: 32px; height: 32px; border-radius: 50%; }
.choices button:hover, .choices button[aria-pressed=true] { background: var(--violet-bg); outline: 1px solid var(--violet); }
.logout { margin-right: auto; }
.field-error { margin-top: 12px; }
</style>
