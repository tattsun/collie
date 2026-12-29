import { useState } from 'preact/hooks'
import { t } from '../i18n'
import type { Draft } from '../settingsDrafts'
import { toast, toastError } from '../store'
import { SaveBar } from './SettingRow'

/** A name in a row: typed, then saved with what `save` does. required: it can't be left empty. */
export function NameForm({ label, draft, max, placeholder, note, required, save }: { label: string; draft: Draft<string>; max?: number; placeholder?: string; note?: string; required?: boolean; save: (name: string) => Promise<unknown> }) {
  const [busy, setBusy] = useState(false)
  const ready = !required || !!draft.value.trim()
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
        if (!ready) return
        setBusy(true)
        const name = draft.value
        save(name)
          .then(() => {
            draft.done(name)
            toast(t('Saved'))
          })
          .catch(toastError)
          .finally(() => setBusy(false))
      }}
    >
      <input class="input" value={draft.value} maxLength={max} placeholder={placeholder} aria-label={label} onInput={(e) => draft.set((e.target as HTMLInputElement).value)} />
      {note && <p class="dim small">{note}</p>}
      <SaveBar dirty={draft.dirty} ready={ready} busy={busy} onDrop={draft.drop} />
    </form>
  )
}
