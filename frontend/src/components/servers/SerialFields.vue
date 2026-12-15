<script setup lang="ts">
import {computed, onMounted} from 'vue'
import {t} from '../../i18n'
import {useSerialProfilesStore} from '../../stores/serialProfiles'
import {portKey} from '../../utils/serial'
import {serialMessage, type SerialDeviceHint, type SerialOptions} from '../../services/serial'
import {Button, Field, Input} from '../ui'
import SearchSelect from '../ui/select/SearchSelect.vue'

const options = defineModel<SerialOptions>({required: true})
const profiles = useSerialProfilesStore()
const rates = [1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200, 230400, 460800, 921600]
const port = computed(() => profiles.portStatus === 'ready'
  ? profiles.ports.find(port => portKey(port.portName) === portKey(options.value.portName))
  : undefined)
function describeDevice(hint: SerialDeviceHint): string {
  return [hint.vid && hint.pid ? `${hint.vid}:${hint.pid}` : '', hint.serialNumber].filter(Boolean).join(' · ')
}
const notice = computed(() => {
  if (profiles.portStatus === 'error') return serialMessage('enumeration_failed')
  if (profiles.portStatus === 'loading') return t('正在读取串口…')
  if (!profiles.ports.length) return t('连接设备后刷新端口，也可以先保存配置。')
  if (!options.value.portName) return ''
  if (!port.value) return t('未找到此端口，可以先保存配置。')
  const saved = options.value.deviceHint
  const current = port.value.deviceHint
  const differs = (a?: string, b?: string) => !!a && !!b && a.toUpperCase() !== b.toUpperCase()
  if (differs(saved.vid, current.vid) || differs(saved.pid, current.pid) ||
      (saved.serialNumber && current.serialNumber && saved.serialNumber !== current.serialNumber)) {
    return t('设备身份已变化。原设备 {0}，当前设备 {1}。请重新选择端口确认。', [describeDevice(saved), describeDevice(current)])
  }
  return [port.value.busyInApp ? t('本应用占用') : t('已检测到'), describeDevice(current) || t('仅按端口名识别')].join(' · ')
})

function choosePort(name: string) {
  const selected = profiles.ports.find(port => port.portName === name)
  if (selected) options.value = {...options.value, portName: name, deviceHint: {...selected.deviceHint}}
}
function typePort(value: string | number | undefined) {
  options.value = {...options.value, portName: String(value ?? ''), deviceHint: {}}
}

onMounted(() => { void profiles.refreshPorts() })
</script>

<template>
  <div class="space-y-3">
    <Field :label="t('串口')" html-for="serial-port-name" required>
      <div class="flex gap-2">
        <SearchSelect
          class="min-w-0 flex-1"
          :aria-label="t('选择检测到的串口')"
          :model-value="port?.portName ?? ''"
          :options="[{value: '', label: t('选择端口')}, ...profiles.ports.map(item => ({value: item.portName, label: item.displayName}))]"
          @update:model-value="choosePort"
        />
        <Button size="sm" :loading="profiles.portStatus === 'loading'" @click="profiles.refreshPorts()">{{ t('刷新端口') }}</Button>
      </div>
      <Input id="serial-port-name" class="mt-2" :model-value="options.portName" :placeholder="t('端口名，也可手动输入')" autocomplete="off" @update:model-value="typePort" />
      <p v-if="notice" class="mt-1 text-xs text-mist" role="status">{{ notice }}</p>
    </Field>
    <div class="grid grid-cols-2 gap-3">
      <Field :label="t('波特率')" html-for="serial-rate">
        <Input id="serial-rate" type="number" min="300" max="4000000" step="1" list="serial-rates" :model-value="options.baudRate" @update:model-value="options.baudRate = Number($event)" />
        <datalist id="serial-rates"><option v-for="rate in rates" :key="rate" :value="rate" /></datalist>
      </Field>
      <Field :label="t('数据位')" html-for="serial-data-bits">
        <SearchSelect id="serial-data-bits" :model-value="String(options.dataBits)" :options="[{value:'8', label:'8'}, {value:'7', label:'7'}]" @update:model-value="options.dataBits = Number($event)" />
      </Field>
      <Field :label="t('校验')" html-for="serial-parity">
        <SearchSelect id="serial-parity" v-model="options.parity" :options="[{value:'none', label:t('无')}, {value:'even', label:t('偶校验')}, {value:'odd', label:t('奇校验')}]" />
      </Field>
      <Field :label="t('停止位')" html-for="serial-stop-bits">
        <SearchSelect id="serial-stop-bits" :model-value="String(options.stopBits)" :options="[{value:'1', label:'1'}, {value:'2', label:'2'}]" @update:model-value="options.stopBits = Number($event)" />
      </Field>
      <Field :label="t('回车发送')" html-for="serial-enter-mode">
        <SearchSelect id="serial-enter-mode" v-model="options.enterMode" :options="[{value:'cr',label:'CR'}, {value:'lf',label:'LF'}, {value:'crlf',label:'CRLF'}]" />
      </Field>
      <div><span class="field-label">{{ t('流控') }}</span><p class="mt-2 text-sm text-mist">{{ t('无') }}</p></div>
    </div>
    <p class="text-xs text-mist">{{ t('打开端口可能改变控制线状态，部分设备会复位。') }}</p>
  </div>
</template>
