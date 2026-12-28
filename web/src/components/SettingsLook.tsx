// Settings → Look and language.
import { useState } from 'preact/hooks'
import { api } from '../api'
import { serverName } from '../appname'
import { lang, setLang, t, type Lang } from '../i18n'
import { draftOf, type Draft } from '../settingsDrafts'
import { desktop, me, roomDefault, roomOn, toast, toastError } from '../store'
import { theme, themeName } from '../theme'
import { ThemePicker } from './Appearance'
import { patchSessionPrefs } from './SessionPrefs'
import { SaveBar, SettingBlock, SettingField, SettingFixed, SettingRow, SettingSwitch } from './SettingRow'

/** A name in a row: typed, then saved with what `save` does. */
function NameForm({ label, draft, max, placeholder, note, save }: { label: string; draft: Draft<string>; max?: number; placeholder?: string; note?: string; save: (name: string) => Promise<unknown> }) {
  const [busy, setBusy] = useState(false)
  return (
    <form
      class="col gap"
      onSubmit={(e) => {
        e.preventDefault()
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
      <SaveBar dirty={draft.dirty} busy={busy} onDrop={draft.drop} />
    </form>
  )
}

export function LookTopic() {
  const [busy, setBusy] = useState(false)
  const user = me.value
  // The people, and what is for all of them: not in the desktop app.
  const server = !!user?.admin && !desktop.value
  const name = draftOf('look/display-name', user?.displayName || '')
  const called = draftOf('look/server-name', serverName.value)
  return (
    <>
      <SettingBlock title={t('Appearance')}>
        <SettingRow at="theme" name={t('Theme')} sub={t('On all of your devices')} value={themeName(theme.value)}>
          {() => <ThemePicker />}
        </SettingRow>
        <SettingField at="language" name={t('Language')} sub={t('This device only')}>
          <select class="select" value={lang.value} onChange={(e) => setLang((e.target as HTMLSelectElement).value as Lang)}>
            <option value="en">English</option>
            <option value="ja">日本語</option>
          </select>
        </SettingField>
      </SettingBlock>

      <SettingBlock title={t('Room')} lead={t('The agents of the sessions you can see, drawn at work in a pixel-art office, live. It is in the sidebar, on a phone under More.')}>
        <SettingSwitch
          at="room"
          name={t('Show the Room')}
          sub={roomDefault.value ? t('Just for you') : t('An admin turned it off for everyone; you can still turn it on for yourself.')}
          checked={roomOn.value}
          onChange={(v) => patchSessionPrefs({ room: v }).catch(toastError)}
        />
        {server && (
          <SettingSwitch
            at="room-for-all"
            name={t('Show the Room to everyone')}
            sub={t('Unless they turn it off for themselves')}
            checked={roomDefault.value}
            disabled={busy}
            onChange={(v) => {
              setBusy(true)
              api('PATCH', '/api/admin/settings', { room: v })
                .catch(toastError)
                .finally(() => setBusy(false))
            }}
          />
        )}
      </SettingBlock>

      <SettingBlock title={t('Names')}>
        <SettingRow at="display-name" name={t('Display name')} sub={t('What the others see you as')} value={user?.displayName} unsaved={name.dirty}>
          {() => <NameForm label={t('Display name')} draft={name} save={(displayName) => api('PATCH', '/api/me', { displayName })} />}
        </SettingRow>
        <SettingFixed name={t('User name')} sub={user?.admin ? t('Administrator') : t('Member')} value={<span class="mono">{user?.name}</span>} />
        {server && (
          <SettingRow at="server-name" name={t('Server name')} sub={t('The whole server')} value={serverName.value || 'Collie'} unsaved={called.dirty}>
            {() => (
              <NameForm
                label={t('Server name')}
                draft={called}
                max={40}
                placeholder="Collie"
                note={t('Shown in place of “Collie” in the browser tab, the list’s header and the sign-in page, and as the name of the app when someone adds Collie to their Home Screen. Empty, it is Collie.')}
                save={(name) => api('PATCH', '/api/admin/settings', { name: name.trim() })}
              />
            )}
          </SettingRow>
        )}
      </SettingBlock>
    </>
  )
}
