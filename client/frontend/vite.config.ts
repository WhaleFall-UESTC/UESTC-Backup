import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'

const outDir = fileURLToPath(new URL('./dist', import.meta.url))

// Node 24 在 Windows 中文路径下 fs.rmSync 会静默不删文件，逐项删除并保留 .gitkeep
function clearDir(dir: string, keepGitkeep = false) {
  if (!fs.existsSync(dir)) return
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (keepGitkeep && entry.name === '.gitkeep') continue
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      clearDir(full)
      fs.rmdirSync(full)
    } else {
      fs.unlinkSync(full)
    }
  }
}

const cleanDistPlugin: Plugin = {
  name: 'clean-dist',
  apply: 'build',
  buildStart() {
    clearDir(outDir, true)
  },
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [vue(), cleanDistPlugin],
  build: {
    emptyOutDir: false,
  },
})
