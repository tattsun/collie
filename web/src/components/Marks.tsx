import type { Session } from '../types'
import { groupById, mine, projectById, sessionById, userName } from '../store'
import { t } from '../i18n'
import { IFromHome, IHome, IUsers } from './icons'

// Small marks on a session, in the lists and its header: who can view it,
// whether it is a conversation in my Home, and whether my Home agent
// started it. The last two must not look alike: a Home conversation has
// an outlined accent chip ⌂ Home where others have their project; a
// session Home started has a dim house with an arrow out of it, no word.

/** Mine, and the members of its project's group can view it. */
export const sharedByMe = (s: Session) => mine(s) && !!s.shared && !!projectById.value.get(s.projectId)?.ownerGroup

/** Who can view a shared session. */
export function sharedTitle(s: Session): string {
  const name = groupById.value.get(projectById.value.get(s.projectId)?.ownerGroup || '')?.name
  return name ? t('Members of {name} can view it', { name }) : t('Members of the group can view it')
}

/** The Home conversation that started s, if it is still there. */
export const homeConversation = (s: Session) => (s.startedByHome ? sessionById.value.get(s.startedByHome) : undefined)

/** That my Home agent started s, and from where. */
export function startedByHomeTitle(s: Session): string {
  const c = homeConversation(s)
  if (c) return t('Started by your Home agent in “{title}”', { title: c.title })
  return s.schedule ? t('Started by a schedule your Home agent made') : t('Started by your Home agent')
}

/** In a list row: my Home agent started it; named: from which conversation, in words. */
export function HomeMark({ s, size = 11, named }: { s: Session; size?: number; named?: boolean }) {
  if (!s.startedByHome) return null
  const title = startedByHomeTitle(s)
  const from = named && homeConversation(s)
  if (from)
    return (
      <span class="srow-home named" title={title}>
        <IFromHome size={size} />
        <span>{from.title}</span>
      </span>
    )
  return (
    <span class="srow-home" role="img" title={title} aria-label={title}>
      <IFromHome size={size} />
    </span>
  )
}

/** In a list row, in place of the project: it is a conversation in my
 *  Home. In the header (href), the link to Home. */
export function HomeChip({ href }: { href?: string }) {
  const title = t('A conversation with your Home agent')
  const body = (
    <>
      <IHome size={11} />
      {t('Home')}
    </>
  )
  return href ? (
    <a class="home-chip" href={href} title={title}>
      {body}
    </a>
  ) : (
    <span class="home-chip" title={title}>
      {body}
    </span>
  )
}

/** In a list row, who sees it besides its owner: someone else's names its
 *  owner (it is shared with their group, or I wouldn't see it); mine says
 *  Shared when the group can view it, and nothing when it is private. */
export function WhoMark({ s }: { s: Session }) {
  if (!mine(s))
    return (
      <span class="srow-by">
        <IUsers size={11} /> {userName(s.owner)}
      </span>
    )
  if (!sharedByMe(s)) return null
  return (
    <span class="srow-by" title={sharedTitle(s)}>
      <IUsers size={11} /> {t('Shared')}
    </span>
  )
}

/** In the session's header: my Home agent started it, linking to the Home
 *  conversation that did. */
export function HomeSub({ s }: { s: Session }) {
  if (!s.startedByHome) return null
  const c = homeConversation(s)
  const title = startedByHomeTitle(s)
  return c ? (
    <a class="sub-link home-mark" href={`#/s/${c.id}`} title={title} aria-label={title}>
      <IFromHome size={11} />
    </a>
  ) : (
    <span class="sub-item home-mark" role="img" title={title} aria-label={title}>
      <IFromHome size={11} />
    </span>
  )
}

/** In the session's info: Home, and the Home conversation that started it. */
export function StartedByHomeInfo({ s }: { s: Session }) {
  const c = homeConversation(s)
  return c ? <a href={`#/s/${c.id}`}>{t('Home')} · {c.title}</a> : <span>{t('Home')}</span>
}
