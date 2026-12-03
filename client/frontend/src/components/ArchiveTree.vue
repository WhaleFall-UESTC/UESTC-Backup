<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { ArchiveRecord } from '../api'
import { fmtSize } from '../format'

const KIND_FILE = 1
const KIND_DIR = 2
const KIND_SYMLINK = 3

type TreeState = 'all' | 'some' | 'none'

interface TreeNode {
  path: string
  name: string
  kind: number
  size: number
  modTime: string
  children: TreeNode[]
  expanded: boolean
  selected: boolean
  state: TreeState
  filtered: boolean
  forced: boolean
}

export interface ArchiveSelection {
  only: string[]
  files: number
  bytes: number
}

const props = defineProps<{ records: ArchiveRecord[] }>()
const emit = defineEmits<{ change: [ArchiveSelection] }>()

const query = ref('')
const hits = ref(0)
const root = ref<TreeNode>(makeNode('', '', KIND_DIR, 0, ''))

function makeNode(path: string, name: string, kind: number, size: number, modTime: string): TreeNode {
  return { path, name, kind, size, modTime, children: [], expanded: false, selected: true, state: 'all', filtered: false, forced: false }
}

function buildTree(records: ArchiveRecord[]) {
  const next = makeNode('', '', KIND_DIR, 0, '')
  const nodes = new Map<string, TreeNode>([['', next]])
  for (const record of records) {
    const parts = record.path.split('/').filter(Boolean)
    if (!parts.length) continue
    let parent = next
    let prefix = ''
    for (let i = 0; i < parts.length - 1; i++) {
      prefix = prefix ? `${prefix}/${parts[i]}` : parts[i]
      let child = nodes.get(prefix)
      if (!child) {
        child = makeNode(prefix, parts[i], KIND_DIR, 0, '')
        nodes.set(prefix, child)
        parent.children.push(child)
      }
      parent = child
    }
    const name = parts[parts.length - 1]
    const path = parts.join('/')
    const existing = nodes.get(path)
    if (existing) {
      existing.kind = record.kind
      existing.size = record.size
      existing.modTime = record.mod_time
    } else {
      const node = makeNode(path, name, record.kind, record.size, record.mod_time)
      nodes.set(path, node)
      parent.children.push(node)
    }
  }
  for (const node of next.children) {
    if (node.kind === KIND_DIR) node.expanded = true
  }
  root.value = next
  recompute()
  filterTree()
}

function recompute() {
  let files = 0
  let bytes = 0
  const walk = (node: TreeNode): TreeState | null => {
    if (node.kind === KIND_SYMLINK) {
      node.state = 'none'
      return null
    }
    const childStates = node.children.map(walk).filter((s): s is TreeState => s !== null)
    if (node.kind === KIND_DIR && childStates.length) {
      node.state = childStates.every((s) => s === 'all') ? 'all' : childStates.some((s) => s !== 'none') ? 'some' : 'none'
    } else {
      node.state = node.selected ? 'all' : 'none'
    }
    if (node.kind === KIND_FILE) {
      if (node.selected) {
        files++
        bytes += node.size
      }
    }
    return node.state
  }
  const states = root.value.children.map(walk).filter((s): s is TreeState => s !== null)
  root.value.state = states.length && states.every((s) => s === 'all') ? 'all' : states.some((s) => s !== 'none') ? 'some' : 'none'
  selection.value = { only: root.value.state === 'all' ? [] : root.value.children.flatMap(collectOnly), files, bytes }
  emit('change', selection.value)
}

function collectOnly(node: TreeNode): string[] {
  if (node.kind === KIND_SYMLINK || node.state === 'none') return []
  if (node.kind === KIND_DIR && node.state === 'all') return [node.path]
  const out: string[] = []
  if (node.kind === KIND_FILE && node.selected) out.push(node.path)
  for (const child of node.children) {
    for (const path of collectOnly(child)) out.push(path)
  }
  return out
}

function setSelected(node: TreeNode, selected: boolean) {
  if (node.kind === KIND_SYMLINK) return
  node.selected = selected
  for (const child of node.children) setSelected(child, selected)
}

function toggle(node: TreeNode, checked: boolean) {
  setSelected(node, checked)
  recompute()
}

function toggleAll(checked: boolean) {
  for (const child of root.value.children) setSelected(child, checked)
  recompute()
}

function filterTree() {
  const q = query.value.trim().toLowerCase()
  hits.value = 0
  const walk = (node: TreeNode): boolean => {
    const hit = !!q && node.name.toLowerCase().includes(q)
    const below = node.children.map(walk).some(Boolean)
    node.filtered = !!q && !hit && !below
    node.forced = !!q && below
    if (hit) hits.value++
    return hit || below
  }
  for (const child of root.value.children) walk(child)
}

const visibleRows = computed(() => {
  const rows: { node: TreeNode; depth: number }[] = []
  const walk = (node: TreeNode, depth: number) => {
    if (node.filtered) return
    rows.push({ node, depth })
    if (node.kind === KIND_DIR && (node.expanded || node.forced)) {
      for (const child of node.children) walk(child, depth + 1)
    }
  }
  for (const child of root.value.children) walk(child, 0)
  return rows
})

const selection = ref<ArchiveSelection>({ only: [], files: 0, bytes: 0 })
const allChecked = computed(() => root.value.state === 'all')
const allIndeterminate = computed(() => root.value.state === 'some')

function highlight(name: string): { text: string; hit: boolean }[] {
  const q = query.value.trim().toLowerCase()
  if (!q) return [{ text: name, hit: false }]
  const lower = name.toLowerCase()
  const parts: { text: string; hit: boolean }[] = []
  let at = 0
  while (at < name.length) {
    const found = lower.indexOf(q, at)
    if (found < 0) {
      parts.push({ text: name.slice(at), hit: false })
      break
    }
    if (found > at) parts.push({ text: name.slice(at, found), hit: false })
    parts.push({ text: name.slice(found, found + q.length), hit: true })
    at = found + q.length
  }
  return parts
}

function formatDate(value: string): string {
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

watch(() => props.records, buildTree, { immediate: true })
watch(query, filterTree)
</script>

<template>
  <div>
    <div class="search-row">
      <div class="search"><svg class="ico sm"><use href="#i-search" /></svg><input v-model="query" class="input" placeholder="搜索文件…" aria-label="搜索文件" /></div>
      <button v-if="query" type="button" class="btn sm secondary" @click="query = ''"><svg class="ico sm"><use href="#i-x" /></svg>清除</button>
    </div>
    <p v-if="query" class="search-result hint">找到 {{ hits }} 个结果，勾选不变</p>
    <div class="card tree-card">
      <div class="tree-toolbar">
        <label class="check-row"><input type="checkbox" :checked.prop="allChecked" :indeterminate.prop="allIndeterminate" @change="toggleAll(($event.target as HTMLInputElement).checked)" />全选</label>
        <span class="hint">已选 {{ selection.files }} 个文件，{{ fmtSize(selection.bytes) }}</span>
      </div>
      <ul class="tree">
        <li v-for="row in visibleRows" :key="row.node.path">
          <div class="tree-row" :style="{ paddingLeft: `${16 + row.depth * 28}px` }">
            <span v-if="row.node.kind === 3" class="box-pad"></span>
            <input v-else type="checkbox" :checked.prop="row.node.state === 'all'" :indeterminate.prop="row.node.state === 'some'" :aria-label="row.node.name" @change="toggle(row.node, ($event.target as HTMLInputElement).checked)" />
            <button v-if="row.node.kind === 2" type="button" class="twist" :class="{ collapsed: !row.node.expanded && !row.node.forced }" aria-label="展开或折叠" @click="row.node.expanded = !row.node.expanded"><svg class="ico sm"><use href="#i-chevron-down" /></svg></button>
            <span v-else class="twist-pad"></span>
            <svg class="ico sm type-ico"><use :href="`#i-${row.node.kind === 2 ? 'folder' : row.node.kind === 3 ? 'link' : 'file'}`" /></svg>
            <span class="tree-name"><template v-for="(part, i) in highlight(row.node.name)" :key="i"><mark v-if="part.hit">{{ part.text }}</mark><template v-else>{{ part.text }}</template></template><template v-if="row.node.kind === 2">/</template></span>
            <span v-if="row.node.kind === 3" class="tree-note">符号链接，这个版本还原不了</span>
            <template v-else-if="row.node.kind === 1"><span class="tree-size">{{ fmtSize(row.node.size) }}</span><span class="tree-date">{{ formatDate(row.node.modTime) }}</span></template>
          </div>
        </li>
      </ul>
      <div v-if="!visibleRows.length" class="no-matches">没有匹配的记录</div>
    </div>
  </div>
</template>
