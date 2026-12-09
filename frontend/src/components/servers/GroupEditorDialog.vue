<script setup lang="ts">
import {t as $t} from '../../i18n'
import {computed, ref, watch} from 'vue'
import {Button, Dialog, Input, Select, Textarea} from '../ui'
import Icon from '../Icon.vue'
import {normalizeGroupPath, splitGroupPath, validateGroupNameInput} from '../../utils/groupTree'

const props = defineProps<{
  modelValue: boolean
  mode: 'create' | 'rename'
  parentPath: string
  groupPaths: string[]
  initialValue: string
  error: string
  submitting: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  submit: [values: string[]]
  clearError: []
}>()

const value = ref('')
const parent = ref('')
const localError = ref('')
const dirty = ref(false)

watch(
  () => [props.modelValue, props.initialValue, props.mode, props.parentPath] as const,
  ([open]) => {
    if (!open) return
    value.value = props.initialValue
    parent.value = props.parentPath
    localError.value = ''
    dirty.value = false
  },
  {immediate: true},
)

watch([value, parent], ([next, nextParent]) => {
  localError.value = ''
  dirty.value = next !== props.initialValue || nextParent !== props.parentPath
  if (props.error) emit('clearError')
})

const names = computed(() => value.value.split(/\r?\n/).map(name => name.trim()).filter(Boolean))
const rawPaths = computed(() => names.value.map(name => [parent.value, name].filter(Boolean).join('/')))
const paths = computed(() => [...new Set(rawPaths.value.map(path => normalizeGroupPath(path).normalize('NFC')))])
const previews = computed(() => {
  if (props.mode === 'rename') {
    return [[...splitGroupPath(props.parentPath), value.value.trim() || $t('分组名称')]]
  }
  return paths.value.length
    ? paths.value.map(splitGroupPath)
    : [[...splitGroupPath(parent.value), $t('分组名称')]]
})

const validation = computed(() => {
  if (props.mode === 'rename') {
    const leaf = value.value.trim()
    if (!leaf) return $t('请输入分组名称')
    if (leaf.includes('/')) return $t('重命名只支持修改当前层名称')
    if (leaf === '.' || leaf === '..') return $t('分组名称不能是 . 或 ..')
    if ([...leaf].length > 32) return $t('每级分组名称不能超过 32 个字符')
    if (/[\u0000-\u001f\u007f]/.test(leaf)) return $t('分组名称不能包含控制字符')
    return ''
  }
  if (!names.value.length) return $t('请输入分组名称')
  if (names.value.some(name => name.startsWith('/') || name.endsWith('/'))) return $t('分组名称不能以 / 开头或结尾')
  return rawPaths.value.map(path => validateGroupNameInput(path.normalize('NFC'))).find(Boolean) ?? ''
})

const message = computed(() => props.error || localError.value || (dirty.value ? validation.value : ''))

const open = computed({
  get: () => props.modelValue,
  set: (next: boolean) => emit('update:modelValue', next),
})

const title = computed(() => (props.mode === 'create' ? $t('新建子分组') : $t('重命名分组')))

function submit() {
  if (props.submitting) return
  if (validation.value) {
    localError.value = validation.value
    return
  }
  emit('submit', props.mode === 'create' ? paths.value : [value.value.trim()])
}
</script>

<template>
  <Dialog v-model="open" :title="title" :width="440" :close-disabled="submitting" initial-focus="#group-editor-input">
    <div class="group-editor">
      <template v-if="mode === 'create'">
        <label class="label" for="group-editor-parent">{{ $t('父分组') }}</label>
        <Select id="group-editor-parent" v-model="parent" :disabled="submitting">
          <option value="">{{ $t('根目录') }}</option>
          <option v-for="path in groupPaths" :key="path" :value="path">{{ path }}</option>
        </Select>
      </template>
      <label class="label" for="group-editor-input">{{ $t('分组名称') }}</label>
      <Textarea
        v-if="mode === 'create'"
        id="group-editor-input"
        v-model="value"
        rows="3"
        spellcheck="false"
        :invalid="!!message"
        :disabled="submitting"
        :placeholder="$t('每行一个分组，支持父组/子组')"
        @keydown.ctrl.enter.prevent="submit"
        @keydown.meta.enter.prevent="submit"
      />
      <Input
        v-else
        id="group-editor-input"
        v-model="value"
        autocomplete="off"
        spellcheck="false"
        :aria-invalid="!!message"
        :disabled="submitting"
        @keyup.enter="submit"
      />
      <div class="previews" :aria-label="$t('分组路径预览')">
        <div v-for="parts in previews" :key="parts.join('/')" class="preview" :title="parts.join(' / ')">
          <Icon name="folder" :size="13" />
          <template v-for="(part, index) in parts" :key="index">
            <span v-if="index" class="slash">/</span>
            <span class="part">{{ part }}</span>
          </template>
        </div>
      </div>
      <p v-if="mode === 'rename'" class="hint">{{ $t('只修改当前层名称，子分组与服务器会自动跟随。') }}</p>
      <p v-if="message" class="error" role="alert">{{ message }}</p>
    </div>
    <template #footer>
      <Button variant="ghost" :disabled="submitting" @click="open = false">{{ $t('取消') }}</Button>
      <Button variant="primary" :disabled="submitting || !!validation" @click="submit">
        {{ submitting ? $t('保存中…') : $t('保存') }}
      </Button>
    </template>
  </Dialog>
</template>

<style scoped>
.group-editor {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.label {
  font-size: 10.5px;
  font-weight: 600;
  letter-spacing: 0.1em;
  text-transform: uppercase;
  color: var(--muted-foreground);
}
.previews {
  display: grid;
  gap: 4px;
  max-height: 120px;
  overflow-y: auto;
}
.preview {
  display: flex;
  align-items: center;
  gap: 5px;
  min-height: 28px;
  padding: 4px 8px;
  border-radius: var(--radius-small);
  background: var(--field-bg);
  box-shadow: inset 0 0 0 1px var(--line);
  color: var(--foreground-secondary);
  font-size: 12px;
  overflow: hidden;
}
.preview svg {
  flex: none;
  color: var(--accent-bg);
}
.part {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.part:last-child {
  color: var(--foreground);
  font-weight: 500;
}
.slash {
  color: var(--muted-foreground);
  opacity: 0.7;
}
.hint {
  margin: 0;
  color: var(--muted-foreground);
  font-size: 11.5px;
  line-height: 1.5;
}
.error {
  margin: 0;
  color: var(--destructive);
  font-size: 12px;
}
</style>
