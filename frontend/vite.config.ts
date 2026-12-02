import {execFileSync} from 'node:child_process'
import {fileURLToPath, URL} from 'node:url'
import {defineConfig, type Plugin} from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import {bundledFonts} from './build/bundled-fonts'

/** 读取 git 信息（tag / 提交号）；非 git 环境或命令失败时返回空串。 */
function gitOutput(args: string[]): string {
  try {
    return execFileSync('git', args, {encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore']}).trim()
  } catch {
    return ''
  }
}

const commit = gitOutput(['rev-parse', '--short', 'HEAD'])
const branch = process.env.APP_BRANCH?.trim() || gitOutput(['branch', '--show-current'])
// Use only version tags reachable from this commit. This avoids showing a newer tag
// that exists elsewhere in the repository but is not part of this build's history.
const versionTags = gitOutput(['tag', '--merged', 'HEAD', '--sort=-version:refname'])
  .split(/\r?\n/)
  .filter(tag => /^v?\d+(?:\.\d+){1,2}(?:[-+][0-9A-Za-z.-]+)?$/.test(tag))
const gitTag = versionTags[0] || ''
const describedVersion = gitOutput(['describe', '--tags', '--always', '--dirty']) || 'dev'
const branchVersion = branch === 'dev'
  ? (gitTag ? `${gitTag}-dev.${commit || 'unknown'}` : `dev.${commit || 'unknown'}`)
  : (branch === 'main' || branch === 'master')
    ? gitTag || describedVersion
    : gitOutput(['describe', '--tags', '--exact-match', 'HEAD']) || describedVersion
// Explicit APP_VERSION remains available for custom packaging; normal builds follow
// the main/dev branch display convention above.
const version = process.env.APP_VERSION?.trim() || branchVersion
const buildTime = new Date().toISOString()

/**
 * `@wailsio/runtime` 的 drag.js 在模块加载时会注册一个 50ms 的 window 轮询，等 wails
 * 环境就绪。jsdom 环境销毁后该定时器仍可能触发并读取 window，导致 vitest 以
 * "Unhandled Error" 退出（此时所有测试其实是绿的）。测试里换成空模块即可，
 * drag.js 只做 DOM 副作用，不导出任何符号；生产构建不受影响。
 */
function neutralizeWailsDragPolling(): Plugin {
  const stubId = '\0ding-ssh:wails-drag-stub'
  return {
    name: 'ding-ssh:neutralize-wails-drag-polling',
    enforce: 'pre',
    apply: (_config, env) => env.mode === 'test',
    resolveId(id, importer) {
      if (id !== './drag.js' || !importer) return null
      return /[\\/]@wailsio[\\/]runtime[\\/]dist[\\/]index\.js$/.test(importer) ? stubId : null
    },
    load(id) {
      return id === stubId ? 'export {}' : null
    },
  }
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [bundledFonts(), vue(), tailwindcss(), neutralizeWailsDragPolling()],
  resolve: {alias: {'@': fileURLToPath(new URL('./src', import.meta.url))}},
  define: {
    __APP_VERSION__: JSON.stringify(version),
    __APP_TAG__: JSON.stringify(gitTag),
    __APP_COMMIT__: JSON.stringify(commit),
    __BUILD_TIME__: JSON.stringify(buildTime),
  },
  optimizeDeps: {
    include: ['zmodem.js'],
  },
  build: {
    // Keep all shipped font bytes visible to the font budget, including tiny shards.
    assetsInlineLimit: filePath => /\.(?:woff2?|ttf|otf)$/i.test(filePath) ? false : undefined,
    commonjsOptions: {
      include: [/zmodem\.js/, /node_modules/],
    },
    rollupOptions: {
      output: {
        // Split the terminal renderer and framework runtime: the app shell stays small,
        // while xterm/vue chunks are cached independently between releases.
        manualChunks: {
          'vendor-xterm': ['@xterm/xterm', '@xterm/addon-fit', '@xterm/addon-webgl'],
          'vendor-vue': ['vue', 'pinia'],
        },
      },
    },
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
    // 让 Vite 处理 wails runtime（默认会被外置成原生 ESM 直接执行），
    // neutralizeWailsDragPolling 才能在测试里拦截它的 drag.js。
    server: {deps: {inline: [/[\\/]@wailsio[\\/]runtime[\\/]/]}},
  },
})
