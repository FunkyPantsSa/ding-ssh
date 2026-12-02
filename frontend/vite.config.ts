import {execFileSync} from 'node:child_process'
import {fileURLToPath, URL} from 'node:url'
import {defineConfig} from 'vite'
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

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [bundledFonts(), vue(), tailwindcss()],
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
  },
})
