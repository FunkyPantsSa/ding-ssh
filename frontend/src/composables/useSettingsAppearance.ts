import {t} from '../i18n'
import {isWebMode} from '../services/web-runtime'
import {chooseBrowserFiles} from '../services/browser-files'
import {computed, reactive, watch, type Ref} from 'vue'
import {sshService} from '../services/ssh'
import {defaultAppearance, defaultFonts, defaultTheme, useSettingsStore} from '../stores/settings'
import {defaultPreset, paletteToTheme, presetById, resolveActiveTerminalPalette, generateArcTerminalPalette, PRESETS} from '../theme/presets'
import {normalizeSeed} from '../theme/engine'
import {systemTone} from './useSystemTone'
import type {Fonts, MaterialMode, Theme, UIAppearance} from '../types'
import {clamp, deriveHarmonizedSecondary} from '../theme/material'

export const TONE_OPTIONS = [{key: 'auto', get label() { return t("跟随系统") }}, {key: 'light', get label() { return t("浅色") }}, {key: 'dark', get label() { return t("深色") }}] as const
export const MODE_OPTIONS = [{key: 'preset', get label() { return t("预设主题") }}, {key: 'custom', get label() { return t("自定义") }}] as const
export const MATERIAL_OPTIONS = [
  {key: 'solid', get label() { return t("实色") }, get desc() { return t("不透明动态配色，最稳定") }},
  {key: 'soft', get label() { return t("柔和毛玻璃") }, get desc() { return t("保留主题染色与区域层级") }},
  {key: 'clear', get label() { return t("通透毛玻璃") }, get desc() { return t("更通透，文字仍由实色层保护") }},
] as const
type AnsiColorKey = 'black' | 'red' | 'green' | 'yellow' | 'blue' | 'magenta' | 'cyan' | 'white' | 'brightBlack' | 'brightRed' | 'brightGreen' | 'brightYellow' | 'brightBlue' | 'brightMagenta' | 'brightCyan' | 'brightWhite'
export const ANSI_FIELDS: {key: AnsiColorKey; label: string}[] = [
  {key: 'black', get label() { return t('黑色') }}, {key: 'red', get label() { return t('红色') }}, {key: 'green', get label() { return t('绿色') }}, {key: 'yellow', get label() { return t('黄色') }},
  {key: 'blue', get label() { return t('蓝色') }}, {key: 'magenta', get label() { return t('品红') }}, {key: 'cyan', get label() { return t('青色') }}, {key: 'white', get label() { return t('白色') }},
  {key: 'brightBlack', get label() { return t("亮黑") }}, {key: 'brightRed', get label() { return t("亮红") }}, {key: 'brightGreen', get label() { return t("亮绿") }}, {key: 'brightYellow', get label() { return t("亮黄") }},
  {key: 'brightBlue', get label() { return t("亮蓝") }}, {key: 'brightMagenta', get label() { return t("亮紫") }}, {key: 'brightCyan', get label() { return t("亮青") }}, {key: 'brightWhite', get label() { return t("亮白") }},
]

/** 外观设置的表单状态与持久化边界；页面只负责组合各 section。 */
export function useSettingsAppearance(settings: ReturnType<typeof useSettingsStore>, saving: Ref<boolean>) {
  const themeForm = reactive<Theme>(defaultTheme())
  const appearanceForm = reactive<UIAppearance>(defaultAppearance())
  const fontsForm = reactive<Fonts>(defaultFonts())
  let syncing = false
  const currentTone = computed(() => appearanceForm.baseTone === 'auto' ? systemTone.value : appearanceForm.baseTone)
  const activePreset = computed(() => presetById(appearanceForm.presetId) ?? defaultPreset())

  function syncForms() {
    syncing = true
    Object.assign(themeForm, settings.theme)
    Object.assign(appearanceForm, settings.appearance)
    Object.assign(fontsForm, settings.fonts)
    syncing = false
  }
  async function persistLook() {
    saving.value = true
    try { await settings.applyLook({...appearanceForm}, {...themeForm}, {...fontsForm}) } finally { saving.value = false }
  }
  watch([themeForm, appearanceForm, fontsForm], () => { if (!syncing) void persistLook() }, {deep: true})
  watch(currentTone, (newTone) => {
    const pal = resolveActiveTerminalPalette(appearanceForm, newTone)
    Object.assign(themeForm, paletteToTheme(pal))
  })
  async function selectPreset(id: string) {
    syncing = true; appearanceForm.mode = 'preset'; appearanceForm.presetId = id
    const preset = presetById(id) ?? defaultPreset()
    appearanceForm.primary = preset.primary
    appearanceForm.secondary = preset.secondary
    const resolved = currentTone.value === 'light' ? 'light' : 'dark'
    const pal = resolveActiveTerminalPalette(appearanceForm, resolved)
    Object.assign(themeForm, paletteToTheme(pal))
    syncing = false; await persistLook()
  }
  async function setTone(tone: UIAppearance['baseTone']) {
    syncing = true
    appearanceForm.baseTone = tone
    const resolved = tone === 'auto' ? systemTone.value : tone
    const pal = resolveActiveTerminalPalette(appearanceForm, resolved)
    Object.assign(themeForm, paletteToTheme(pal))
    syncing = false
    await persistLook()
  }
  async function setSeedColor(color: string) {
    syncing = true
    const seed = normalizeSeed(color)
    appearanceForm.mode = 'custom'
    appearanceForm.presetId = 'custom'
    appearanceForm.primary = seed
    appearanceForm.secondary = deriveHarmonizedSecondary(seed)
    const resolved = currentTone.value === 'light' ? 'light' : 'dark'
    const pal = resolveActiveTerminalPalette(appearanceForm, resolved)
    Object.assign(themeForm, paletteToTheme(pal))
    syncing = false
    await persistLook()
  }
  async function setMode(mode: UIAppearance['mode']) {
    syncing = true; appearanceForm.mode = mode
    syncing = false; await persistLook()
  }
  async function setMaterialMode(mode: MaterialMode) {
    syncing = true
    appearanceForm.materialMode = mode
    // Keep the legacy boolean in sync for older components / scripts.
    appearanceForm.glassEnabled = mode !== 'solid'
    syncing = false
    await persistLook()
  }
  async function setAtmosphere(value: number) {
    syncing = true
    const next = Math.round(clamp(value, 0, 100))
    appearanceForm.atmosphere = next
    appearanceForm.colorIntensity = next
    syncing = false
    await persistLook()
  }
  async function setSeparation(value: number) {
    syncing = true
    appearanceForm.surfaceSeparation = Math.round(clamp(value, 0, 100))
    syncing = false
    await persistLook()
  }
  async function resetTheme() { syncing = true; Object.assign(themeForm, defaultTheme()); syncing = false; await persistLook() }
  async function resetAppearance() {
    syncing = true; Object.assign(appearanceForm, defaultAppearance()); Object.assign(fontsForm, defaultFonts())
    syncing = false; await persistLook()
  }
  async function pickBgImage() {
    if (isWebMode()) {
      const [file] = await chooseBrowserFiles({accept: 'image/png,image/jpeg,image/webp,image/gif'})
      if (!file) return
      if (file.size > 2 * 1024 * 1024) throw new Error(t('背景图片不能超过 2 MiB'))
      themeForm.bgImage = await new Promise<string>((resolve, reject) => {const reader = new FileReader(); reader.onload = () => resolve(String(reader.result)); reader.onerror = () => reject(reader.error); reader.readAsDataURL(file)})
      return
    }
    const path = await sshService.selectImageFile(); if (path) themeForm.bgImage = path
  }
  return {themeForm, appearanceForm, fontsForm, currentTone, activePreset, syncForms, selectPreset, setTone, setSeedColor, setMode, setMaterialMode, setAtmosphere, setSeparation, resetTheme, resetAppearance, pickBgImage, PRESETS}
}
