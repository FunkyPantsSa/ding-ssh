import {defineStore} from 'pinia'
import {TransferHistory, UpdateTransferHistory} from '../../bindings/ding-ssh/internal/apphost/sftpservice'
import {isDesktop} from '../services/desktop-environment'
import {EventsOn} from '../services/desktop'
import {TRANSFER_HISTORY_KEY, TRANSFER_HISTORY_LIMIT, loadTransferHistory, saveTransferHistory, reviveTransferRecords} from '../services/transfers'
import {useToast} from '../composables/useToast'
import {errorText, t} from '../i18n'
import type {TransferRecord} from '../types'

function report(error: unknown) {
  useToast().error(t('无法更新传输历史'), errorText(error), 'transfer-history')
}

export const useTransfersStore = defineStore('transfers', {
  state: () => ({
    records: isDesktop() ? [] as TransferRecord[] : loadTransferHistory(),
    revision: -1,
  }),
  getters: {
    uploads: (s) => s.records.filter((r) => r.direction === 'upload'),
    downloads: (s) => s.records.filter((r) => r.direction === 'download'),
    failed: (s) => s.records.filter((r) => r.status !== 'done'),
  },
  actions: {
    observe() {
      if (!isDesktop()) {
        const onStorage = (event: StorageEvent) => {
          if (event.key === TRANSFER_HISTORY_KEY) this.records = loadTransferHistory()
        }
        window.addEventListener('storage', onStorage)
        return () => window.removeEventListener('storage', onStorage)
      }
      let disposed = false
      let pending = false
      let again = false
      const load = async () => {
        if (disposed) return
        if (pending) { again = true; return }
        pending = true
        try {
          if (this.revision < 0) {
            const old = loadTransferHistory()
            if (old.length) {
              await UpdateTransferHistory('import', '', old)
              try { localStorage.removeItem(TRANSFER_HISTORY_KEY) } catch { /* import is idempotent */ }
            }
          }
          const snapshot = await TransferHistory(this.revision)
          if (!disposed && snapshot.revision > this.revision) {
            this.revision = snapshot.revision
            this.records = reviveTransferRecords(snapshot.records)
          }
        } catch (e) {
          if (!disposed) report(e)
        } finally {
          pending = false
          if (again) { again = false; void load() }
        }
      }
      const off = EventsOn<number>('sftp:history', revision => {
        if (revision > this.revision) void load()
      })
      window.addEventListener('focus', load)
      void load()
      return () => {
        disposed = true
        off()
        window.removeEventListener('focus', load)
        this.records = []
        this.revision = -1
      }
    },
    add(record: TransferRecord) {
      if (isDesktop()) return UpdateTransferHistory('add', '', [record]).catch(report)
      this.records = [record, ...this.records.filter(r => r.id !== record.id)].slice(0, TRANSFER_HISTORY_LIMIT)
      saveTransferHistory(this.records)
    },
    remove(id: string) {
      if (isDesktop()) return UpdateTransferHistory('remove', id, []).catch(report)
      this.records = this.records.filter((r) => r.id !== id)
      saveTransferHistory(this.records)
    },
    clear() {
      if (isDesktop()) return UpdateTransferHistory('clear', '', []).catch(report)
      this.records = []
      saveTransferHistory([])
    },
  },
})
