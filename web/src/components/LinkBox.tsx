import { t } from '../i18n'
import { toast } from '../store'
import { copyText } from '../util'
import { IX } from './icons'

/** A one-time sign-in link, to copy. Closed or left, it isn't shown again. */
export function LinkBox({ url, onClose }: { url: string; onClose: () => void }) {
  return (
    <div class="card link-box">
      <div class="row gap">
        <input class="input mono small grow" readOnly value={url} aria-label={t('Link')} onFocus={(e) => (e.target as HTMLInputElement).select()} />
        <button type="button" class="btn small" onClick={() => copyText(url).then((ok) => toast(ok ? t('Copied') : t('Copy failed')))}>
          {t('Copy')}
        </button>
        <button type="button" class="icon-btn" onClick={onClose} aria-label={t('Close')}>
          <IX size={14} />
        </button>
      </div>
      <p class="dim small">{t('One-time link. Open it on the other device; anyone with it can use it until it expires.')}</p>
    </div>
  )
}
