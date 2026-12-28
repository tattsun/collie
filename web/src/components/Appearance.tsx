import { t } from '../i18n'
import { roomDefault, roomOn, toastError } from '../store'
import { chooseTheme, theme, THEMES, themeName, type ThemeId } from '../theme'
import { cls } from '../util'
import { patchSessionPrefs } from './SessionPrefs'
import { ICheck } from './icons'
import { Toggle } from './ui'

/** A small picture of a theme: its page and a card with text, a button and the status colors. */
function Preview({ id }: { id: Exclude<ThemeId, 'system'> }) {
  return (
    <span class="tp" data-theme={id}>
      <span class="tp-card">
        <span class="tp-text">Aa</span>
        <span class="tp-line" />
        <span class="tp-row">
          <span class="tp-btn" />
          <span class="tp-dots">
            <i class="run" />
            <i class="wait" />
            <i class="err" />
            <i class="done" />
          </span>
        </span>
      </span>
    </span>
  )
}

/** Account → Appearance: my color theme, saved for all of my devices. */
export function AppearanceCard() {
  const pick = (id: ThemeId) => chooseTheme(id, (v) => patchSessionPrefs({ theme: v })).catch(toastError)
  return (
    <section class="card col gap" data-at="theme">
      <h3>{t('Appearance')}</h3>
      <div class="theme-grid" role="group" aria-label={t('Theme')}>
        {THEMES.map(({ id }) => {
          const on = theme.value === id
          return (
            <button key={id} class={cls('theme-opt', on && 'on')} aria-pressed={on} onClick={() => pick(id)}>
              <span class="tp-frame" aria-hidden="true">
                {id === 'system' ? (
                  <>
                    <Preview id="light" />
                    <Preview id="dark" />
                  </>
                ) : (
                  <Preview id={id} />
                )}
              </span>
              <span class="theme-name">
                {themeName(id)}
                {on && <ICheck size={13} />}
              </span>
            </button>
          )
        })}
      </div>
      <p class="dim small">{t('Saved to your account: your other devices follow. System matches each device’s light or dark mode.')}</p>
      <Toggle
        at="room"
        checked={roomOn.value}
        onChange={(v) => patchSessionPrefs({ room: v }).catch(toastError)}
        label={t('Room')}
        hint={
          roomDefault.value
            ? t('Adds the Room, in the sidebar (under More on a phone): the agents of the sessions you can see, drawn at work in a pixel-art office, live.')
            : t('Adds the Room, in the sidebar (under More on a phone): the agents of the sessions you can see, drawn at work in a pixel-art office, live. An admin turned it off for everyone; you can still turn it on for yourself.')
        }
      />
    </section>
  )
}
