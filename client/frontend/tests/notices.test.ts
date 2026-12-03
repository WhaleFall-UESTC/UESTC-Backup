import assert from 'node:assert/strict'
import { afterEach, beforeEach, mock, test } from 'node:test'
import { dismiss, dismissAll, notices, noticeToast, notify } from '../src/store/notices.ts'

beforeEach(() => {
  mock.timers.enable({ apis: ['setTimeout'] })
  dismissAll()
})

afterEach(() => {
  dismissAll()
  mock.timers.reset()
})

test('悬浮通知 5 秒后自动收起并保留历史', () => {
  notify('ok', '备份完成')
  const id = noticeToast.value

  mock.timers.tick(4999)
  assert.equal(noticeToast.value, id)

  mock.timers.tick(1)
  assert.equal(noticeToast.value, 0)
  assert.deepEqual(notices.value.map((n) => n.title), ['备份完成'])
})

test('新通知会重置自动消失计时', () => {
  notify('ok', '第一条')
  mock.timers.tick(3000)
  notify('warn', '第二条')
  const id = noticeToast.value

  mock.timers.tick(4999)
  assert.equal(noticeToast.value, id)

  mock.timers.tick(1)
  assert.equal(noticeToast.value, 0)
  assert.deepEqual(notices.value.map((n) => n.title), ['第二条', '第一条'])
})

test('手动关闭通知会清理自动消失计时', () => {
  notify('fail', '备份失败')
  dismiss(noticeToast.value)

  mock.timers.tick(5000)
  assert.equal(noticeToast.value, 0)
  assert.equal(notices.value.length, 0)
})
