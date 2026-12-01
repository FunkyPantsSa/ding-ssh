# ding-ssh frontend / 前端

Vue 3 + TypeScript + Vite frontend shared by the Wails desktop app and the headless browser server.

Vue 3 + TypeScript + Vite 前端，由 Wails 桌面应用与无桌面浏览器服务共用。

## Development / 开发

Use Node.js 22.12 or later (see [`.nvmrc`](../.nvmrc)). Run the following from the repository root:

使用 Node.js 22.12 或更高版本（参见 [`.nvmrc`](../.nvmrc)），在仓库根目录执行：

```sh
npm --prefix frontend ci
npm --prefix frontend run dev
```

Vite alone serves the frontend. For the complete desktop application, install the Go and Wails prerequisites described in the root README and run `wails3 dev` from the repository root. The desktop watcher uses port 9245.

单独启动 Vite 仅提供前端页面。运行完整桌面应用时，请按根目录 README 安装 Go 和 Wails 依赖，然后在仓库根目录执行 `wails3 dev`；桌面开发配置使用 9245 端口。

## Verification / 检查

```sh
npm --prefix frontend test
npm --prefix frontend run build
```

The build runs `vue-tsc --noEmit` before Vite and writes generated assets to `frontend/dist/`. Do not commit this directory or `node_modules/`. Wails bindings in `frontend/bindings/` are generated with `wails3 task bindings`; keep them in sync when Go service APIs change.

构建先执行 `vue-tsc --noEmit`，再由 Vite 将产物写入 `frontend/dist/`。请勿提交该目录或 `node_modules/`。Go 服务接口变更后，执行 `wails3 task bindings` 同步 `frontend/bindings/` 中的 Wails 绑定。

## Source layout / 源码结构

- `src/components/`, `src/layouts/`, `src/views/`: UI / 界面组件、布局与页面
- `src/composables/`, `src/stores/`: state and reusable behavior / 状态与复用逻辑
- `src/services/`: desktop/browser backend adapters / 桌面与浏览器后端适配
- `src/theme/`, `build/bundled-fonts.ts`: theme tokens and font loading / 主题与字体加载
- `src/debug/`: UI observation bridge / 界面观测桥接
- `src/locales/en.json`, `src/i18n.ts`: English translations and Chinese source strings / 英文翻译与中文原文

See [中文说明](../README.md) or [English README](../README.en.md) for installation, features, security, server deployment and release builds.
