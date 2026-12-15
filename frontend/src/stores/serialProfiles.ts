import {defineStore} from 'pinia'
import {serialErrorText, serialService, serialMessage, type SerialPortInfo, type SerialProfile} from '../services/serial'

export const useSerialProfilesStore = defineStore('serialProfiles', {
  state: () => ({
    enabled: false,
    available: false,
    profiles: [] as SerialProfile[],
    error: '',
    loading: false,
    ports: [] as SerialPortInfo[],
    portStatus: 'unchecked' as 'unchecked' | 'loading' | 'ready' | 'error',
    portRevision: 0,
    profileRevision: 0,
  }),
  actions: {
    async init() {
      try {
        const info = await serialService.init()
        this.enabled = !!info?.enabled
        this.available = !!info?.profilesAvailable
        if (this.enabled) await this.load()
      } catch (error) {
        this.error = serialErrorText(error)
      }
    },
    async load() {
      if (!this.enabled) return
      if (!this.available) {
        this.error = serialMessage('profiles_unavailable')
        return
      }
      const revision = ++this.profileRevision
      this.loading = true
      try {
        const profiles = await serialService.profiles()
        if (revision === this.profileRevision) {
          this.profiles = profiles
          this.error = ''
        }
      } catch (error) {
        if (revision === this.profileRevision) this.error = serialErrorText(error)
      } finally {
        if (revision === this.profileRevision) this.loading = false
      }
    },
    async refreshPorts() {
      if (!this.enabled) return
      const revision = ++this.portRevision
      this.portStatus = 'loading'
      try {
        const ports = await serialService.ports()
        if (revision === this.portRevision) {
          this.ports = ports
          this.portStatus = 'ready'
        }
      } catch {
        if (revision === this.portRevision) this.portStatus = 'error'
      }
    },
    async save(profile: SerialProfile) {
      const saved = await serialService.save(profile)
      // Refresh from the store so concurrent edits and the recent timestamp agree.
      await this.load()
      return saved
    },
    async remove(id: string) {
      await serialService.remove(id)
      await this.load()
    },
  },
})
